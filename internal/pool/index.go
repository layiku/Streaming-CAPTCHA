package pool

import (
	"encoding/binary"
	"io"
	"math"
	"unsafe"
)

// IndexRecord is the 24-byte record written into every .idx file.
// Layout (little-endian):
//
//	[0:8]   ByteOffset     uint64  — file offset of NALU in paired .h264 file
//	[8:12]  NaluLength     uint32  — byte length of NALU
//	[12:16] LuminanceDelta float32 — CIELAB DeltaL* of the pulse frame
//	[16:20] CRC32          uint32  — CRC32/IEEE of NALU bytes
//	[20:24] Reserved       uint32  — zero (future use)
type IndexRecord struct {
	ByteOffset     uint64
	NaluLength     uint32
	LuminanceDelta float32
	CRC32          uint32
	Reserved       uint32
}

// compile-time size assertion: IndexRecord must be exactly 24 bytes.
// If the struct is not 24 bytes this produces a negative-size array error.
var _ [24 - unsafe.Sizeof(IndexRecord{})]byte

// WriteIndex encodes records to w in binary little-endian format.
// Each record is written as exactly 24 bytes.
func WriteIndex(w io.Writer, records []IndexRecord) error {
	var buf [24]byte
	for i := range records {
		r := &records[i]
		binary.LittleEndian.PutUint64(buf[0:8], r.ByteOffset)
		binary.LittleEndian.PutUint32(buf[8:12], r.NaluLength)
		binary.LittleEndian.PutUint32(buf[12:16], math.Float32bits(r.LuminanceDelta))
		binary.LittleEndian.PutUint32(buf[16:20], r.CRC32)
		binary.LittleEndian.PutUint32(buf[20:24], r.Reserved)
		if _, err := w.Write(buf[:]); err != nil {
			return err
		}
	}
	return nil
}

// ReadIndex decodes n records from r.
func ReadIndex(r io.Reader, n int) ([]IndexRecord, error) {
	records := make([]IndexRecord, n)
	var buf [24]byte
	for i := range records {
		if _, err := io.ReadFull(r, buf[:]); err != nil {
			return nil, err
		}
		records[i] = IndexRecord{
			ByteOffset:     binary.LittleEndian.Uint64(buf[0:8]),
			NaluLength:     binary.LittleEndian.Uint32(buf[8:12]),
			LuminanceDelta: math.Float32frombits(binary.LittleEndian.Uint32(buf[12:16])),
			CRC32:          binary.LittleEndian.Uint32(buf[16:20]),
			Reserved:       binary.LittleEndian.Uint32(buf[20:24]),
		}
	}
	return records, nil
}
