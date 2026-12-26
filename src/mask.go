package main

// dispMask reads modelDispMask0-31; b starts at the first byte that holds them.
func dispMask(b []byte) (m uint32) {
	for i, p := range [32][2]byte{{0, 0}, {0, 1}, {0, 2}, {0, 3}, {0, 4}, {0, 5}, {0, 6}, {0, 7}, {1, 0}, {1, 1}, {1, 2}, {1, 3}, {1, 4}, {1, 5}, {1, 6}, {1, 7}, {4, 0}, {4, 1}, {4, 2}, {4, 3}, {4, 4}, {4, 5}, {4, 6}, {4, 7}, {5, 0}, {5, 1}, {5, 2}, {5, 3}, {5, 4}, {5, 5}, {5, 6}, {5, 7}} {
		if b[p[0]]>>p[1]&1 == 1 {
			m |= 1 << uint(i)
		}
	}
	return
}
