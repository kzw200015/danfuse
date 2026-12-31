package danmaku

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
)

// Fingerprint 按 (timeMs, mode, color, text, seq) 使用显式定长/长度前缀二进制编码计算 SHA-256，
// 生成带 "fp:" 前缀的确定性十六进制指纹，防止任意 text 内容造成跨字段碰撞；
// 供无稳定原生 ID 的平台与文件格式共用，与正整数原生 ID 隔离（禁止使用行号）。
func Fingerprint(timeMs int32, mode Mode, color uint32, text string, seq int) string {
	h := sha256.New()
	var fixed [9]byte
	binary.BigEndian.PutUint32(fixed[0:4], uint32(timeMs))
	fixed[4] = byte(mode)
	binary.BigEndian.PutUint32(fixed[5:9], color)
	h.Write(fixed[:])

	var lenAndSeq [8]byte
	binary.BigEndian.PutUint64(lenAndSeq[:], uint64(len(text)))
	h.Write(lenAndSeq[:])
	h.Write([]byte(text))

	binary.BigEndian.PutUint64(lenAndSeq[:], uint64(int64(seq)))
	h.Write(lenAndSeq[:])

	var sum [sha256.Size]byte
	h.Sum(sum[:0])
	return "fp:" + hex.EncodeToString(sum[:])
}

type fingerprintKey struct {
	timeMs int32
	mode   Mode
	color  uint32
	text   string
}

// Fingerprinter 跟踪同一批次内相同 (timeMs, mode, color, text) 出现的序号并生成确定性指纹。
// 零值立即可用。
type Fingerprinter struct {
	counts map[fingerprintKey]int
}

// Next 返回该弹幕在当前批次中对应的确定性内容指纹，并将同位置同内容计数加一。
func (f *Fingerprinter) Next(timeMs int32, mode Mode, color uint32, text string) string {
	if f.counts == nil {
		f.counts = make(map[fingerprintKey]int)
	}
	key := fingerprintKey{timeMs: timeMs, mode: mode, color: color, text: text}
	seq := f.counts[key]
	f.counts[key] = seq + 1
	return Fingerprint(timeMs, mode, color, text, seq)
}
