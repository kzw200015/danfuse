package danmaku

import "strings"

// CleanText 清洗弹幕正文：去掉非法的 UTF-8 字节和 NUL（PostgreSQL 的 text 存不了），
// 以及 XML 1.0 不允许的控制字符与非字符（U+FFFE、U+FFFF），保证落库与导出 XML 均合法。
func CleanText(text string) string {
	return strings.Map(dropXMLInvalid, strings.ToValidUTF8(text, ""))
}

// dropXMLInvalid 供 strings.Map 用：XML 1.0 不允许的字符（含 NUL）返回 -1 去掉。
// 合法的 UTF-8 里不会出现代理项，超出 U+10FFFF 的码点也不会出现，只需排除 C0 控制字符（制表、换行、回车除外）与 U+FFFE、U+FFFF。
func dropXMLInvalid(r rune) rune {
	if (r < 0x20 && r != '\t' && r != '\n' && r != '\r') || r == 0xFFFE || r == 0xFFFF {
		return -1
	}
	return r
}
