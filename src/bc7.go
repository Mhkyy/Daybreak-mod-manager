package main

// BC7 block decoder (Microsoft's published format description).

var bc7Modes = [8]struct{ ns, pb, rb, isb, cb, ab, epb, spb, ib, ib2 uint }{
	{3, 4, 0, 0, 4, 0, 1, 0, 3, 0}, {2, 6, 0, 0, 6, 0, 0, 1, 3, 0}, {3, 6, 0, 0, 5, 0, 0, 0, 2, 0}, {2, 6, 0, 0, 7, 0, 1, 0, 2, 0},
	{1, 0, 2, 1, 5, 6, 0, 0, 2, 3}, {1, 0, 2, 0, 7, 8, 0, 0, 2, 2}, {1, 0, 0, 0, 7, 7, 1, 0, 4, 0}, {2, 6, 0, 0, 5, 5, 1, 0, 2, 0}}

var bc7P2 = [64]uint16{0xcccc, 0x8888, 0xeeee, 0xecc8, 0xc880, 0xfeec, 0xfec8, 0xec80, 0xc800, 0xffec, 0xfe80, 0xe800, 0xffe8, 0xff00, 0xfff0, 0xf000,
	0xf710, 0x008e, 0x7100, 0x08ce, 0x008c, 0x7310, 0x3100, 0x8cce, 0x088c, 0x3110, 0x6666, 0x366c, 0x17e8, 0x0ff0, 0x718e, 0x399c,
	0xaaaa, 0xf0f0, 0x5a5a, 0x33cc, 0x3c3c, 0x55aa, 0x9696, 0xa55a, 0x73ce, 0x13c8, 0x324c, 0x3bdc, 0x6996, 0xc33c, 0x9966, 0x0660,
	0x0272, 0x04e4, 0x4e40, 0x2720, 0xc936, 0x936c, 0x39c6, 0x639c, 0x9336, 0x9cc6, 0x817e, 0xe718, 0xccf0, 0x0fcc, 0x7744, 0xee22}

var bc7P3 = [64]uint32{0xaa685050, 0x6a5a5040, 0x5a5a4200, 0x5450a0a8, 0xa5a50000, 0xa0a05050, 0x5555a0a0, 0x5a5a5050,
	0xaa550000, 0xaa555500, 0xaaaa5500, 0x90909090, 0x94949494, 0xa4a4a4a4, 0xa9a59450, 0x2a0a4250,
	0xa5945040, 0x0a425054, 0xa5a5a500, 0x55a0a0a0, 0xa8a85454, 0x6a6a4040, 0xa4a45000, 0x1a1a0500,
	0x0050a4a4, 0xaaa59090, 0x14696914, 0x69691400, 0xa08585a0, 0xaa821414, 0x50a4a450, 0x6a5a0200,
	0xa9a58000, 0x5090a0a8, 0xa8a09050, 0x24242424, 0x00aa5500, 0x24924924, 0x24499224, 0x50a50a50,
	0x500aa550, 0xaaaa4444, 0x66660000, 0xa5a0a5a0, 0x50a050a0, 0x69286928, 0x44aaaa44, 0x66666600,
	0xaa444444, 0x54a854a8, 0x95809580, 0x96969600, 0xa85454a8, 0x80959580, 0xaa141414, 0x96960000,
	0xaaaa1414, 0xa05050a0, 0xa0a5a5a0, 0x96000000, 0x40804080, 0xa9a8a9a8, 0xaaaaaa44, 0x2a4a5254}

var bc7A2 = [64]byte{15, 15, 15, 15, 15, 15, 15, 15, 15, 15, 15, 15, 15, 15, 15, 15, 15, 2, 8, 2, 2, 8, 8, 15, 2, 8, 2, 2, 8, 8, 2, 2,
	15, 15, 6, 8, 2, 8, 15, 15, 2, 8, 2, 2, 2, 15, 15, 6, 6, 2, 6, 8, 15, 15, 2, 2, 15, 15, 15, 15, 15, 2, 2, 15}
var bc7A3a = [64]byte{3, 3, 15, 15, 8, 3, 15, 15, 8, 8, 6, 6, 6, 5, 3, 3, 3, 3, 8, 15, 3, 3, 6, 10, 5, 8, 8, 6, 8, 5, 15, 15,
	8, 15, 3, 5, 6, 10, 8, 15, 15, 3, 15, 5, 15, 15, 15, 15, 3, 15, 5, 5, 5, 8, 5, 10, 5, 10, 8, 13, 15, 12, 3, 3}
var bc7A3b = [64]byte{15, 8, 8, 3, 15, 15, 3, 8, 15, 15, 15, 15, 15, 15, 15, 8, 15, 8, 15, 3, 15, 8, 15, 8, 3, 15, 6, 10, 15, 15, 10, 8,
	15, 3, 15, 10, 10, 8, 9, 10, 6, 15, 8, 15, 3, 6, 6, 8, 15, 3, 15, 15, 15, 15, 15, 15, 15, 15, 15, 15, 3, 15, 15, 8}

var bc7W = map[uint][]int{2: {0, 21, 43, 64}, 3: {0, 9, 18, 27, 37, 46, 55, 64}, 4: {0, 4, 9, 13, 17, 21, 26, 30, 34, 38, 43, 47, 51, 55, 60, 64}}

func bc7(b []byte, px *[16][4]byte) {
	lo, hi := le.Uint64(b), le.Uint64(b[8:])
	get := func(n uint) int {
		if n == 0 {
			return 0
		}
		v := lo & (1<<n - 1)
		lo = lo>>n | hi<<(64-n)
		hi >>= n
		return int(v)
	}
	mode := 0
	for mode < 8 && get(1) == 0 {
		mode++
	}
	if mode == 8 {
		*px = [16][4]byte{}
		return
	}
	m := bc7Modes[mode]
	part, rot, isel := get(m.pb), get(m.rb), get(m.isb)
	var e [6][4]int
	ne := int(m.ns) * 2
	for c := 0; c < 3; c++ {
		for i := 0; i < ne; i++ {
			e[i][c] = get(m.cb)
		}
	}
	for i := 0; i < ne && m.ab > 0; i++ {
		e[i][3] = get(m.ab)
	}
	cb, ab := m.cb, m.ab
	if m.epb+m.spb > 0 {
		var p [6]int
		for i := 0; i < ne; i++ {
			if m.epb > 0 || i&1 == 0 {
				p[i] = get(1)
			} else {
				p[i] = p[i-1]
			}
		}
		for i := 0; i < ne; i++ {
			for c := range e[i] {
				e[i][c] = e[i][c]<<1 | p[i]
			}
		}
		cb++
		if ab > 0 {
			ab++
		}
	}
	for i := 0; i < ne; i++ {
		for c := 0; c < 3; c++ {
			v := e[i][c] << (8 - cb)
			e[i][c] = v | v>>cb
		}
		if ab > 0 {
			v := e[i][3] << (8 - ab)
			e[i][3] = v | v>>ab
		} else {
			e[i][3] = 255
		}
	}
	sub := func(i int) int {
		switch m.ns {
		case 2:
			return int(bc7P2[part] >> uint(i) & 1)
		case 3:
			return int(bc7P3[part] >> (2 * uint(i)) & 3)
		}
		return 0
	}
	var ia, ib [16]int
	for i := range ia {
		n := m.ib
		if i == 0 || m.ns == 2 && i == int(bc7A2[part]) || m.ns == 3 && (i == int(bc7A3a[part]) || i == int(bc7A3b[part])) {
			n--
		}
		ia[i] = get(n)
	}
	if m.ib2 > 0 {
		for i := range ib {
			n := m.ib2
			if i == 0 {
				n--
			}
			ib[i] = get(n)
		}
	}
	for i := range px {
		s := sub(i) * 2
		wc := bc7W[m.ib][ia[i]]
		wa := wc
		if m.ib2 > 0 {
			wa = bc7W[m.ib2][ib[i]]
			if isel == 1 {
				wc, wa = wa, wc
			}
		}
		var q [4]int
		for c := range q {
			w := wc
			if c == 3 {
				w = wa
			}
			q[c] = ((64-w)*e[s][c] + w*e[s+1][c] + 32) >> 6
		}
		if rot > 0 {
			q[3], q[rot-1] = q[rot-1], q[3]
		}
		px[i] = [4]byte{byte(q[0]), byte(q[1]), byte(q[2]), byte(q[3])}
	}
}
