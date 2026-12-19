package catalog

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"github.com/kzw200015/danfuse/backend/internal/chconvert"
)

// jpShinjitaiToSimplified OpenCC t2s 未覆盖且无简体歧义的日文新字体到简体汉字映射（源自 OpenCC JPVariantsRev），
// 使简体关键词能够命中含日文新字体汉字的日文原名（如 剣→剑、桜→樱、黒→黑、戦→战）。
var jpShinjitaiToSimplified = map[rune]rune{
	'両': '两', '乗': '乘', '亀': '龟', '亜': '亚', '仏': '佛', '仮': '假', '伝': '传', '価': '价',
	'倹': '俭', '児': '儿', '円': '圆', '処': '处', '剣': '剑', '剤': '剂', '剰': '剩', '労': '劳',
	'効': '效', '勅': '敕', '勧': '劝', '勲': '勋', '単': '单', '厳': '严', '収': '收', '呉': '吴',
	'呪': '咒', '唖': '哑', '営': '营', '噛': '啮', '団': '团', '囲': '围', '図': '图', '圏': '圈',
	'圧': '压', '塁': '垒', '塩': '盐', '増': '增', '壊': '坏', '壌': '壤', '壱': '壹', '売': '卖',
	'変': '变', '奨': '奖', '嬢': '娘', '実': '实', '寛': '宽', '対': '对', '専': '专', '巌': '岩',
	'巣': '巢', '巻': '卷', '帯': '带', '帰': '归', '庁': '厅', '広': '广', '廃': '废', '弐': '贰',
	'弾': '弹', '従': '从', '徳': '德', '徴': '征', '応': '应', '恵': '惠', '悩': '恼', '悪': '恶',
	'懐': '怀', '戦': '战', '戯': '戏', '戸': '户', '戻': '戾', '払': '拂', '抜': '拔', '択': '择',
	'拝': '拜', '拠': '据', '拡': '扩', '挙': '举', '挿': '插', '捜': '搜', '掲': '揭', '掻': '搔',
	'揺': '摇', '摂': '摄', '撃': '击', '撹': '搅', '斉': '齐', '斎': '斋', '晩': '晚', '暁': '晓',
	'暦': '历', '曁': '暨', '曽': '曾', '栄': '荣', '桜': '樱', '桟': '栈', '検': '检', '楡': '榆',
	'楽': '乐', '様': '样', '権': '权', '歓': '欢', '歩': '步', '歯': '齿', '歳': '岁', '歴': '历',
	'毎': '每', '気': '气', '汚': '污', '沢': '泽', '浄': '净', '浜': '滨', '涙': '泪', '渇': '渴',
	'済': '济', '渉': '涉', '渋': '涩', '渓': '溪', '満': '满', '滝': '泷', '瀬': '濑', '焔': '焰',
	'焼': '烧', '犠': '牺', '猟': '猎', '獣': '兽', '畳': '叠', '痩': '瘦', '痺': '痹', '発': '发',
	'皐': '皋', '県': '县', '砕': '碎', '稲': '稻', '穂': '穗', '穏': '稳', '穣': '穰', '竜': '龙',
	'粋': '粹', '粛': '肃', '粧': '妆', '糸': '丝', '経': '经', '絵': '绘', '継': '继', '続': '续',
	'総': '总', '縁': '缘', '縄': '绳', '縦': '纵', '繊': '纤', '繍': '绣', '聡': '聪', '聴': '听',
	'脳': '脑', '臓': '脏', '舎': '舍', '舗': '铺', '芸': '艺', '茘': '荔', '荘': '庄', '蔵': '藏',
	'薫': '薰', '薬': '药', '蛍': '萤', '蝋': '蜡', '覇': '霸', '覚': '觉', '覧': '览', '観': '观',
	'訳': '译', '読': '读', '譲': '让', '豊': '丰', '賛': '赞', '転': '转', '軽': '轻', '輌': '辆',
	'辺': '边', '逓': '递', '遅': '迟', '郷': '乡', '酔': '醉', '醤': '酱', '醸': '酿', '釈': '释',
	'鉄': '铁', '鉱': '矿', '銭': '钱', '鋳': '铸', '錬': '炼', '関': '关', '闘': '斗', '陥': '陷',
	'険': '险', '隠': '隐', '雑': '杂', '霊': '灵', '頼': '赖', '顕': '显', '駅': '驿', '駆': '驱',
	'騒': '骚', '験': '验', '髄': '髓', '髪': '发', '鴎': '鸥', '鶏': '鸡', '鹸': '碱', '麺': '面',
	'黒': '黑', '黙': '默', '鼈': '鳖', '齢': '龄',
}

type searchCharClass int

const (
	searchClassSeparator searchCharClass = iota
	searchClassLatin
	searchClassDigit
	searchClassCJK
)

// SearchText 目录搜索期的文本规范化结果：
// Words 以单空格分隔词元（保留词边界），Compact 为去空格紧凑串（消除标点/空格差异）。
type SearchText struct {
	Words   string
	Compact string
	HasCJK  bool
}

// NormalizeSearchText 将标题或搜索关键词清洗为适合 PostgreSQL pg_trgm 与词边界匹配的标准形态：
// NFKC → 日文新字体与繁转简字形归一 → 小写 → 按字符类别切词。
func NormalizeSearchText(s string) SearchText {
	cleaned := cleanSearchText(s)
	if cleaned == "" {
		return SearchText{}
	}
	var (
		words   strings.Builder
		compact strings.Builder
		hasCJK  bool
	)
	words.Grow(len(cleaned))
	compact.Grow(len(cleaned))

	forEachSearchToken(cleaned, func(cls searchCharClass, tok string) {
		if cls == searchClassCJK {
			hasCJK = true
		}
		if words.Len() > 0 {
			words.WriteByte(' ')
		}
		words.WriteString(tok)
		compact.WriteString(tok)
	})
	return SearchText{
		Words:   words.String(),
		Compact: compact.String(),
		HasCJK:  hasCJK,
	}
}

// SearchTextWords 返回空格分隔的规范化文本，供目录同步与迁移写入数据库搜索列。
func SearchTextWords(s string) string {
	cleaned := cleanSearchText(s)
	if cleaned == "" {
		return ""
	}
	var words strings.Builder
	words.Grow(len(cleaned))
	forEachSearchToken(cleaned, func(_ searchCharClass, tok string) {
		if words.Len() > 0 {
			words.WriteByte(' ')
		}
		words.WriteString(tok)
	})
	return words.String()
}

func cleanSearchText(s string) string {
	if s == "" {
		return ""
	}
	nfkc := norm.NFKC.String(s)
	hasHan := false
	for _, r := range nfkc {
		if unicode.Is(unicode.Han, r) {
			hasHan = true
			break
		}
	}
	if hasHan {
		mapped := strings.Map(func(r rune) rune {
			if r >= 0x4E00 {
				if simp, ok := jpShinjitaiToSimplified[r]; ok {
					return simp
				}
			}
			return r
		}, nfkc)
		nfkc = chconvert.Convert(chconvert.ModeSimplified, mapped)
	}
	return strings.ToLower(nfkc)
}

func forEachSearchToken(s string, fn func(cls searchCharClass, tok string)) {
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		c := classifySearchRune(r)
		j := i + size
		for j < len(s) {
			nr, nsize := utf8.DecodeRuneInString(s[j:])
			if classifySearchRune(nr) != c {
				break
			}
			j += nsize
		}
		if c != searchClassSeparator {
			fn(c, s[i:j])
		}
		i = j
	}
}

func classifySearchRune(r rune) searchCharClass {
	switch {
	case unicode.Is(unicode.Latin, r):
		return searchClassLatin
	case unicode.IsDigit(r):
		return searchClassDigit
	// 长音符"ー"属于 Common 而不是片假名，但它是假名词的一部分（オーバーロード）
	case unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul), r == 'ー':
		return searchClassCJK
	default:
		return searchClassSeparator
	}
}
