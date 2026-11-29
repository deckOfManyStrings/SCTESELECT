package ts

// Framer splits an arbitrary byte stream into aligned TS packets. Input that
// arrives already aligned (the normal case for SRT, 7 packets per message)
// passes straight through. If sync is lost it skips bytes until it finds a
// sync byte that is followed by another one 188 bytes later.
type Framer struct {
	buf     []byte
	skipped uint64
}

// Skipped returns the total number of bytes discarded while resyncing.
func (f *Framer) Skipped() uint64 { return f.skipped }

// Reset drops any partial packet, for example after a reconnect.
func (f *Framer) Reset() { f.buf = f.buf[:0] }

// Push adds data and calls emit for every complete packet, in order.
// emit must not retain the pointer after it returns.
func (f *Framer) Push(data []byte, emit func(*Packet)) {
	// Fast path: nothing buffered and data is aligned.
	if len(f.buf) == 0 {
		for len(data) >= PacketSize && data[0] == SyncByte {
			emit((*Packet)(data[:PacketSize]))
			data = data[PacketSize:]
		}
		if len(data) == 0 {
			return
		}
	}
	f.buf = append(f.buf, data...)
	for {
		// Find sync.
		i := 0
		for i < len(f.buf) {
			if f.buf[i] == SyncByte {
				// Confirm with the next packet's sync byte when we can see it.
				if i+PacketSize < len(f.buf) && f.buf[i+PacketSize] != SyncByte {
					i++
					continue
				}
				break
			}
			i++
		}
		if i > 0 {
			f.skipped += uint64(i)
			f.buf = f.buf[i:]
		}
		if len(f.buf) < PacketSize {
			break
		}
		emit((*Packet)(f.buf[:PacketSize]))
		f.buf = f.buf[PacketSize:]
	}
	// Compact so the buffer does not grow without bound.
	if cap(f.buf) > 4*PacketSize && len(f.buf) < PacketSize {
		f.buf = append(make([]byte, 0, 2*PacketSize), f.buf...)
	}
}
