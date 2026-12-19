package service

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"github.com/kzw200015/danfuse/backend/internal/naming"
)

// parseFileName 参考 Anitomy/Anitogo 的多阶段 Token 流架构解析视频文件名（弹弹 API match 专用），
// 并结合国内常见字幕组写法（中文字幕/季集、全括号命名、双语斜杠、tmdbid 标签、8 位校验和）：
//  1. 词法切分：去视频扩展名，按 UTF-8 字节零拷贝切出括号、分隔符与正文 token，记录括号组号；
//  2. 关键词与显式模式标注：识别外部 ID、CRC32、媒体技术词（区分强特征词与仅括号内/标签后生效的弱特征词，防止误删同名片名）及显式季集；
//  3. 孤立数字标注：优先识别括号内年份与裸分辨率，未识别到年份时再识别括号外标签左侧的 4 位年份；
//  4. 兜底集号定位：识别 " - 01"、[01]、[01v2]/[01 完]/[01 END]、单独 E01 等集号写法；
//  5. 标题提取：取第一段括号外连续未识别 token（全括号文件名则在首组紧邻次组时跳过字幕组）。
func parseFileName(name string) naming.Parsed {
	raw := norm.NFKC.String(strings.TrimSpace(name))
	if raw == "" {
		return naming.Parsed{}
	}
	raw = videoExtPattern.ReplaceAllString(raw, "")

	tokens := tokenizeFileName(raw)
	var p naming.Parsed
	markExplicitAndKeywords(tokens, &p)
	markIsolatedNumbers(tokens, &p)
	markFallbackEpisode(tokens, &p)
	p.Title = extractFileTitle(tokens)
	return p
}

type fileTokenKind int

const (
	tokUnknown fileTokenKind = iota
	tokBracketOpen
	tokBracketClose
	tokDelimiter
	tokDash
	tokSlash
	tokIdentifier
)

type fileToken struct {
	kind     fileTokenKind
	text     string
	groupID  int  // >0 时表示位于该编号的括号组内（从 1 开始）
	cutAfter bool // token 尾部曾剥离粘连的显式季/集（如 "星海旅人第01话"），标题提取到此处应终止
}

func (t fileToken) enclosed() bool {
	return t.groupID > 0 || t.kind == tokBracketOpen || t.kind == tokBracketClose
}

const audioFormatExpr = `ddp\d\.\d|ac3\.?\d\.\d`

var (
	videoExtPattern  = regexp.MustCompile(`(?i)\.(?:mkv|mp4|avi|mov|ts|m2ts|flv|wmv|webm|rmvb|mpg|mpeg|iso)$`)
	crc32Pattern     = regexp.MustCompile(`^[0-9a-fA-F]{8}$`)
	resolutionRegex  = regexp.MustCompile(`(?i)^(?:\d{3,4}p|\d{3,4}x\d{3,4}|4k|8k|uhd)$`)
	audioFormatRegex = regexp.MustCompile(`(?i)^(?:` + audioFormatExpr + `)$`)
	tmdbTagPattern   = regexp.MustCompile(`(?i)^(?:tmdbid=\d+|tmdb-\d+)$`)
	seTokenPattern   = regexp.MustCompile(`(?i)^S(\d{1,4})E(\d{1,4})(?:v\d)?$`)
	epTokenPattern   = regexp.MustCompile(`(?i)^(?:EP?|Vol)(\d{1,4})(?:v\d)?$`)
	ordinalSsnRegex  = regexp.MustCompile(`(?i)^(\d{1,2})(?:st|nd|rd|th)$`)
	numVerPattern    = regexp.MustCompile(`(?i)^(\d{1,4})(?:v\d)?$`)
	// 保护含 "." 的编码与音轨复合词，避免在 Tokenizer 中被按 "." 切碎；匹配后额外校验右边界防止切裂 "5.1ch"/"2.01"。
	protectedTechTokens = regexp.MustCompile(`(?i)^(?:h\.264|h\.265|x\.264|x\.265|` + audioFormatExpr + `|5\.1|7\.1|2\.0)`)
)

// strongMediaKeywords 强特征媒体标签：无论括号内外均可直接识别，不与常规片名冲突。
var strongMediaKeywords = map[string]bool{
	"web-dl": true, "webdl": true, "webrip": true, "bdrip": true, "bluray": true, "blu-ray": true,
	"bdremux": true, "remux": true, "hdtv": true, "dvdrip": true, "tvrip": true,
	"x264": true, "x265": true, "x.264": true, "x.265": true,
	"h264": true, "h265": true, "h.264": true, "h.265": true,
	"hevc": true, "avc": true, "av1": true, "10bit": true, "8bit": true, "hi10p": true, "hevc-10bit": true,
	"flac": true, "eac3": true, "dts-hd": true, "truehd": true, "dovi": true, "hdr10": true, "hdr10+": true,
	"chs": true, "cht": true, "big5": true, "jpsc": true, "jptc": true, "baha": true, "b-global": true,
	"bglobal": true, "assx2": true, "multisub": true, "vcb-studio": true,
}

// weakMediaKeywords 弱特征标签（如 Opus、AAC、Web、RAW、HDR、END、完）：
// 仅在括号内或出现在已有元数据标签之后时才识别，防止误删同名片名（如 "Opus (2025) 1080p.mkv"、"Raw (2016).mkv"）。
var weakMediaKeywords = map[string]bool{
	"aac": true, "ac3": true, "ddp": true, "dts": true, "atmos": true, "opus": true,
	"5.1": true, "7.1": true, "2.0": true, "hdr": true, "dv": true, "web": true, "bd": true, "dvd": true,
	"gb": true, "sub": true, "subs": true, "raw": true, "raws": true, "ma": true,
	"end": true, "fin": true, "完": true, "v2": true, "v3": true, "v4": true,
}

func tokenizeFileName(s string) []fileToken {
	var (
		tokens  []fileToken
		depth   int
		groupID int
	)

	isOpenBracket := func(r rune) bool {
		return r == '[' || r == '(' || r == '【' || r == '{'
	}
	isCloseBracket := func(r rune) bool {
		return r == ']' || r == ')' || r == '】' || r == '}'
	}
	isDelim := func(r rune) bool {
		return unicode.IsSpace(r) || r == '_' || r == '.' || r == ','
	}
	isTechRightBoundary := func(idx int) bool {
		if idx >= len(s) {
			return true
		}
		r, _ := utf8.DecodeRuneInString(s[idx:])
		return isDelim(r) || isCloseBracket(r) || isOpenBracket(r) || r == '-'
	}
	activeGroup := func() int {
		if depth > 0 {
			return groupID
		}
		return 0
	}

	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		switch {
		case isOpenBracket(r):
			if depth == 0 {
				groupID++
			}
			depth++
			tokens = append(tokens, fileToken{kind: tokBracketOpen, groupID: groupID})
			i += size
		case isCloseBracket(r):
			gid := groupID
			if depth > 0 {
				depth--
			}
			tokens = append(tokens, fileToken{kind: tokBracketClose, groupID: gid})
			i += size
		case isDelim(r):
			j := i + size
			for j < len(s) {
				nr, nsize := utf8.DecodeRuneInString(s[j:])
				if !isDelim(nr) {
					break
				}
				j += nsize
			}
			tokens = append(tokens, fileToken{kind: tokDelimiter, groupID: activeGroup()})
			i = j
		case r == '-' && isIsolatedPunct(s, i, size):
			tokens = append(tokens, fileToken{kind: tokDash, text: "-", groupID: activeGroup()})
			i += size
		case r == '/' && isIsolatedPunct(s, i, size):
			tokens = append(tokens, fileToken{kind: tokSlash, text: "/", groupID: activeGroup()})
			i += size
		default:
			// 仅对可能开头的 ASCII 字节尝试 protectedTechTokens，零拷贝切片且校验右边界避免切裂 "5.1ch"/"2.01"
			if maybeProtectedTechByte(s[i]) && i+2 < len(s) {
				if loc := protectedTechTokens.FindStringIndex(s[i:]); loc != nil {
					j := i + loc[1]
					if isTechRightBoundary(j) {
						tokens = append(tokens, fileToken{kind: tokUnknown, text: s[i:j], groupID: activeGroup()})
						i = j
						continue
					}
				}
			}
			j := i + size
			for j < len(s) {
				nr, nsize := utf8.DecodeRuneInString(s[j:])
				if isOpenBracket(nr) || isCloseBracket(nr) || isDelim(nr) {
					break
				}
				if (nr == '-' || nr == '/') && isIsolatedPunct(s, j, nsize) {
					break
				}
				j += nsize
			}
			tokens = append(tokens, fileToken{kind: tokUnknown, text: s[i:j], groupID: activeGroup()})
			i = j
		}
	}
	return tokens
}

func maybeProtectedTechByte(b byte) bool {
	switch b {
	case 'h', 'H', 'x', 'X', 'd', 'D', 'a', 'A', '5', '7', '2':
		return true
	default:
		return false
	}
}

// isIsolatedPunct 判断 s[i:i+size]（'-' 或 '/'）两侧是否由空白/括号/起止边界隔开（避免切断 "WEB-DL"、"Fate/stay night"）。
func isIsolatedPunct(s string, i, size int) bool {
	leftOK := i == 0
	if !leftOK {
		lr, _ := utf8.DecodeLastRuneInString(s[:i])
		leftOK = unicode.IsSpace(lr) || strings.ContainsRune("[({【_.", lr)
	}
	rightOK := i+size >= len(s)
	if !rightOK {
		rr, _ := utf8.DecodeRuneInString(s[i+size:])
		rightOK = unicode.IsSpace(rr) || strings.ContainsRune("])}】_.", rr)
	}
	return leftOK && rightOK
}

// markExplicitAndKeywords Pass 2：标注显式季/集、外部 ID、CRC32 与媒体技术词典。
// 对单 token 或粘连中文显式季集（如 "S01"、"第2季"、"星海旅人第01话"）统一复用 naming.Parse，
// 粘连拆分后保留前置剧名并标记 cutAfter 截断后续副标题。
func markExplicitAndKeywords(tokens []fileToken, p *naming.Parsed) {
	seenIdentifierOutside := false
	for i := range tokens {
		t := &tokens[i]
		if t.kind != tokUnknown {
			continue
		}

		// 1. 外部 ID 标签（[tmdbid=123] / {tmdb-123}）与括号内 8 位 CRC32
		if t.enclosed() && (tmdbTagPattern.MatchString(t.text) || (crc32Pattern.MatchString(t.text) && !isAllDigits(t.text))) {
			t.kind = tokIdentifier
			continue
		}

		// 2. 文件名特有单 token 显式写法（带版本号的 S01E01v2、裸 E05/EP05/Vol01）
		if matchFileExplicitToken(t, p) {
			if !t.enclosed() {
				seenIdentifierOutside = true
			}
			continue
		}

		// 3. 跨多 token 的显式写法：Season 0/2、2nd Season、EP/Episode/Vol 11、第 2 季、第 11 话
		if matchMultiExplicitToken(tokens, i, p) {
			if !t.enclosed() {
				seenIdentifierOutside = true
			}
			continue
		}

		// 4. 强特征技术词（括号内外均识别）
		lower := strings.ToLower(t.text)
		if strongMediaKeywords[lower] || resolutionRegex.MatchString(t.text) || audioFormatRegex.MatchString(t.text) {
			t.kind = tokIdentifier
			if !t.enclosed() {
				seenIdentifierOutside = true
			}
			continue
		}

		// 5. 弱特征技术词：仅括号内，或括号外已有其他标识出现后（右侧）才标为噪声
		if weakMediaKeywords[lower] && (t.enclosed() || seenIdentifierOutside) {
			t.kind = tokIdentifier
			continue
		}

		// 6. 复用 naming.Parse 的全部显式季集规则（覆盖 S01、第2季、第二季、第11话、特别篇、Specials 及粘连写法）
		if p.Season == nil || p.Episode == nil {
			if trimmed, changed := extractInlineExplicit(t.text, p); changed {
				t.text = trimmed
				if trimmed == "" {
					t.kind = tokIdentifier
				} else {
					t.cutAfter = true
				}
				if !t.enclosed() {
					seenIdentifierOutside = true
				}
			}
		}
	}
}

func matchFileExplicitToken(t *fileToken, p *naming.Parsed) bool {
	if m := seTokenPattern.FindStringSubmatch(t.text); m != nil {
		if p.Season == nil {
			s, _ := strconv.Atoi(m[1])
			p.Season = &s
		}
		if p.Episode == nil {
			e, _ := strconv.Atoi(m[2])
			p.Episode = &e
		}
		t.kind = tokIdentifier
		return true
	}
	if p.Episode == nil {
		if m := epTokenPattern.FindStringSubmatch(t.text); m != nil {
			e, _ := strconv.Atoi(m[1])
			p.Episode = &e
			t.kind = tokIdentifier
			return true
		}
	}
	return false
}

func matchMultiExplicitToken(tokens []fileToken, i int, p *naming.Parsed) bool {
	t := &tokens[i]
	nextIdx := nextNonDelim(tokens, i+1)
	if nextIdx < 0 || tokens[nextIdx].kind != tokUnknown || tokens[nextIdx].enclosed() != t.enclosed() {
		return false
	}
	next := &tokens[nextIdx]

	// Season 0 / Season 00 / Season 2
	if p.Season == nil && strings.EqualFold(t.text, "Season") && isAllDigits(next.text) {
		if n, err := strconv.Atoi(next.text); err == nil && n >= 0 && n <= 9999 {
			p.Season = &n
			t.kind, next.kind = tokIdentifier, tokIdentifier
			return true
		}
	}
	// 2nd Season / 3rd Season
	if p.Season == nil && strings.EqualFold(next.text, "Season") {
		if m := ordinalSsnRegex.FindStringSubmatch(t.text); m != nil {
			n, _ := strconv.Atoi(m[1])
			p.Season = &n
			t.kind, next.kind = tokIdentifier, tokIdentifier
			return true
		}
	}
	// EP 11 / Episode 11 / Vol 01
	if p.Episode == nil && (strings.EqualFold(t.text, "EP") || strings.EqualFold(t.text, "Episode") || strings.EqualFold(t.text, "Vol")) {
		if m := numVerPattern.FindStringSubmatch(next.text); m != nil {
			n, _ := strconv.Atoi(m[1])
			p.Episode = &n
			t.kind, next.kind = tokIdentifier, tokIdentifier
			return true
		}
	}
	// 第 2 季 / 第 13 话（带空格拆成 3 个 token 时，拼接后交 naming.Parse 复用同一套数字/中文数字规则）
	if t.text == "第" {
		thirdIdx := nextNonDelim(tokens, nextIdx+1)
		if thirdIdx >= 0 && tokens[thirdIdx].kind == tokUnknown && tokens[thirdIdx].enclosed() == t.enclosed() {
			unit := tokens[thirdIdx].text
			sub := naming.Parse(t.text + next.text + unit)
			if sub.Title != "" {
				return false
			}
			if unit == "季" && p.Season == nil && sub.Season != nil {
				p.Season = sub.Season
				t.kind, next.kind, tokens[thirdIdx].kind = tokIdentifier, tokIdentifier, tokIdentifier
				return true
			}
			if (unit == "话" || unit == "話" || unit == "集") && p.Episode == nil && sub.Episode != nil {
				p.Episode = sub.Episode
				t.kind, next.kind, tokens[thirdIdx].kind = tokIdentifier, tokIdentifier, tokIdentifier
				return true
			}
		}
	}
	return false
}

func extractInlineExplicit(text string, p *naming.Parsed) (string, bool) {
	sub := naming.Parse(text)
	changed := false
	if sub.Season != nil && p.Season == nil {
		p.Season = sub.Season
		changed = true
	}
	if sub.Episode != nil && p.Episode == nil {
		p.Episode = sub.Episode
		changed = true
	}
	if !changed {
		return text, false
	}
	return sub.Title, true
}

// markIsolatedNumbers Pass 3：分两遍标注年份与括号内裸分辨率——
// 第一遍优先识别括号内年份（如 "Blade Runner 2049 (2017).mkv" 中的 2017）和括号内裸分辨率；
// 第二遍仅在尚未识别出年份时，才识别括号外、片名词之后且紧跟标签/括号/横杠的年份（如 "长夜灯塔.2020.1080p.mkv"）。
func markIsolatedNumbers(tokens []fileToken, p *naming.Parsed) {
	unknownCount := 0
	for _, t := range tokens {
		if t.kind == tokUnknown {
			unknownCount++
		}
	}

	for i := range tokens {
		t := &tokens[i]
		if !t.enclosed() || t.kind != tokUnknown || !isAllDigits(t.text) {
			continue
		}
		n, err := strconv.Atoi(t.text)
		if err != nil {
			continue
		}
		if isYearNumber(n) && p.Year == nil && unknownCount > 1 {
			p.Year = &n
			t.kind = tokIdentifier
			unknownCount--
			continue
		}
		if isResolutionNumber(n) {
			t.kind = tokIdentifier
			unknownCount--
		}
	}

	if p.Year != nil {
		return
	}

	seenNonNumericTitle := false
	for i := range tokens {
		t := &tokens[i]
		if t.enclosed() || t.kind != tokUnknown {
			continue
		}
		if !isAllDigits(t.text) {
			seenNonNumericTitle = true
			continue
		}
		n, err := strconv.Atoi(t.text)
		if err == nil && isYearNumber(n) && seenNonNumericTitle && followedByMetaOrDash(tokens, i) {
			p.Year = &n
			t.kind = tokIdentifier
			return
		}
	}
}

// markFallbackEpisode Pass 4：当尚未认出显式集号时，按字幕组常见习惯依次定位集号：
//  1. 孤立 "-" 之后的数字（如 "剧名 - 01"、"剧名 - 01v2"、"剧名 - 01 (25)"）；
//  2. 独立括号内纯集号（如 "[01]"、"【01】"、"[01v2]"、"[01 完]"、"[01 END]"）。
func markFallbackEpisode(tokens []fileToken, p *naming.Parsed) {
	if p.Episode != nil {
		return
	}

	// 1. " - 01" 模式
	for i := range tokens {
		if tokens[i].kind != tokDash || tokens[i].enclosed() {
			continue
		}
		nextIdx := nextNonDelim(tokens, i+1)
		if nextIdx < 0 || tokens[nextIdx].kind != tokUnknown || tokens[nextIdx].enclosed() {
			continue
		}
		if n, ok := parseFallbackEpisode(tokens[nextIdx].text); ok {
			p.Episode = &n
			tokens[i].kind = tokIdentifier
			tokens[nextIdx].kind = tokIdentifier
			return
		}
	}

	// 2. 独立括号内集号 "[01]" / "[01 完]" / "[01 END]"
	for i := range tokens {
		t := &tokens[i]
		if !t.enclosed() || t.kind != tokUnknown {
			continue
		}
		if n, ok := parseFallbackEpisode(t.text); ok && groupHasOnlyThisUnknown(tokens, t.groupID, i) {
			p.Episode = &n
			t.kind = tokIdentifier
			return
		}
	}
}

func parseFallbackEpisode(s string) (int, bool) {
	m := numVerPattern.FindStringSubmatch(s)
	if m == nil {
		return 0, false
	}
	n, _ := strconv.Atoi(m[1])
	if isYearNumber(n) || isResolutionNumber(n) {
		return 0, false
	}
	return n, true
}

// extractFileTitle Pass 5：参照 Anitomy 的 searchForAnimeTitle，
// 优先取括号外第一段连续未识别区间（遇到 tokIdentifier、括号或 cutAfter 终止）；
// 若无括号外正文（全括号字幕组命名），利用 groupID 单调连续性收集前两个未识别括号组，
// 仅当首组就是文件第 1 个括号且紧邻第 2 个括号（groupID == 1 && 2）时跳过字幕组。
func extractFileTitle(tokens []fileToken) string {
	start := -1
	for i, t := range tokens {
		if !t.enclosed() && t.kind == tokUnknown {
			start = i
			break
		}
	}
	if start >= 0 {
		var parts []string
		for i := start; i < len(tokens); i++ {
			t := tokens[i]
			if t.kind == tokIdentifier || t.enclosed() {
				break
			}
			if t.kind == tokUnknown || t.kind == tokDash || t.kind == tokSlash {
				parts = append(parts, t.text)
				if t.cutAfter {
					break
				}
			}
		}
		return strings.Trim(strings.Join(parts, " "), "-_. ")
	}

	// 全括号命名兜底：tokens 中同 groupID 严格连续，只需至多收集前 2 组即可决定标题；
	// 组内保留 "/" 与 "-" 并在已收集词后遇到 tokIdentifier 或 cutAfter 时截断后续副标题。
	type group struct {
		id    int
		words []string
		done  bool
	}
	var groups []group
	for _, t := range tokens {
		if t.groupID == 0 {
			continue
		}
		var cur *group
		if len(groups) > 0 && groups[len(groups)-1].id == t.groupID {
			cur = &groups[len(groups)-1]
		}
		if cur != nil && cur.done {
			continue
		}
		switch t.kind {
		case tokIdentifier:
			if cur != nil {
				cur.done = true
			}
		case tokUnknown:
			if cur == nil {
				if len(groups) == 2 || (len(groups) == 1 && groups[0].id != 1) {
					break
				}
				groups = append(groups, group{id: t.groupID})
				cur = &groups[len(groups)-1]
			}
			cur.words = append(cur.words, t.text)
			if t.cutAfter {
				cur.done = true
			}
		case tokDash, tokSlash:
			if cur != nil {
				cur.words = append(cur.words, t.text)
			}
		}
	}
	if len(groups) == 0 {
		return ""
	}
	chosen := groups[0]
	if len(groups) >= 2 && groups[0].id == 1 && groups[1].id == 2 {
		chosen = groups[1]
	}
	return strings.Trim(strings.Join(chosen.words, " "), "-_. ")
}

func nextNonDelim(tokens []fileToken, from int) int {
	for i := from; i < len(tokens); i++ {
		if tokens[i].kind != tokDelimiter {
			return i
		}
	}
	return -1
}

func followedByMetaOrDash(tokens []fileToken, i int) bool {
	nextIdx := nextNonDelim(tokens, i+1)
	if nextIdx < 0 {
		return false
	}
	k := tokens[nextIdx].kind
	return k == tokIdentifier || k == tokBracketOpen || k == tokDash
}

func groupHasOnlyThisUnknown(tokens []fileToken, groupID, self int) bool {
	for i, t := range tokens {
		if t.groupID != groupID || i == self {
			continue
		}
		if t.kind == tokUnknown {
			return false
		}
	}
	return true
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func isYearNumber(n int) bool {
	return n >= 1900 && n <= 2099
}

func isResolutionNumber(n int) bool {
	return n == 480 || n == 720 || n == 1080 || n == 2160
}
