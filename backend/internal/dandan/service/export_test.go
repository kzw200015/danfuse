package service

import "github.com/kzw200015/danfuse/backend/internal/naming"

// ParseFileName 导出给同包外部测试（service_test）直接验证文件名 Token 流解析边界。
func ParseFileName(name string) naming.Parsed {
	return parseFileName(name)
}
