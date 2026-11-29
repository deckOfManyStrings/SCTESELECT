package ts

// CRC32 computes the MPEG-2 CRC-32 used by PSI and SCTE-35 sections
// (polynomial 0x04C11DB7, initial value 0xFFFFFFFF, no reflection, no final
// XOR). Running it over a whole section including its CRC field yields 0.
func CRC32(data []byte) uint32 {
	crc := uint32(0xFFFFFFFF)
	for _, b := range data {
		crc = crcTable[byte(crc>>24)^b] ^ (crc << 8)
	}
	return crc
}

var crcTable = func() [256]uint32 {
	var t [256]uint32
	for i := range t {
		c := uint32(i) << 24
		for range 8 {
			if c&0x80000000 != 0 {
				c = c<<1 ^ 0x04C11DB7
			} else {
				c <<= 1
			}
		}
		t[i] = c
	}
	return t
}()
