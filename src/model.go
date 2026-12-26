package main

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"path"
	"sort"
	"strings"
)

type vec [3]float32

func (a vec) sub(b vec) vec     { return vec{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }
func (a vec) dot(b vec) float32 { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }
func (a vec) cross(b vec) vec {
	return vec{a[1]*b[2] - a[2]*b[1], a[2]*b[0] - a[0]*b[2], a[0]*b[1] - a[1]*b[0]}
}
func (a vec) norm() vec {
	l := float32(math.Sqrt(float64(a.dot(a))))
	if l == 0 {
		return a
	}
	return vec{a[0] / l, a[1] / l, a[2] / l}
}

type mat struct {
	r [3][3]float32
	t vec
}

func (m *mat) dir(v vec) vec {
	return vec{m.r[0][0]*v[0] + m.r[0][1]*v[1] + m.r[0][2]*v[2], m.r[1][0]*v[0] + m.r[1][1]*v[1] + m.r[1][2]*v[2],
		m.r[2][0]*v[0] + m.r[2][1]*v[1] + m.r[2][2]*v[2]}
}
func (m *mat) pt(v vec) vec {
	d := m.dir(v)
	return vec{d[0] + m.t[0], d[1] + m.t[1], d[2] + m.t[2]}
}
func (m *mat) mul(b *mat) (o mat) {
	for i := 0; i < 3; i++ {
		for j := 0; j < 3; j++ {
			o.r[i][j] = m.r[i][0]*b.r[0][j] + m.r[i][1]*b.r[1][j] + m.r[i][2]*b.r[2][j]
		}
	}
	o.t = m.pt(b.t)
	return
}

type mesh struct {
	mat   string // material name (may start with a display mask, "#10#...")
	mtd   string
	own   string // the colour texture the model itself asks for, if any
	pos   []vec
	nrm   []vec
	uv    [][2]float32
	index []int32
}

func half(h uint16) float32 {
	s, e, f := h>>15, int(h>>10&31), float64(h&1023)
	v := math.Ldexp(1+f/1024, e-15)
	if e == 0 {
		v = math.Ldexp(f/1024, -14)
	}
	if s == 1 {
		v = -v
	}
	return float32(v)
}

// readFLVER decodes the most detailed version of every mesh, in bind pose.
func readFLVER(d []byte) (out []mesh, err error) {
	defer guard(&err)
	if !bytes.HasPrefix(d, []byte("FLVER\x00L\x00")) {
		return nil, errors.New("modèle inconnu")
	}
	g := func(o int) int { return int(i32(d, o)) }
	data, dum, nm, nb, nme, nvb := g(0xc), g(0x14), g(0x18), g(0x1c), g(0x20), g(0x24)
	hidx, nfs, nbl := int(d[0x48]), g(0x50), g(0x54)
	oM := 0x80 + dum*64
	oB := oM + nm*32
	oMe := oB + nb*128
	oFS := oMe + nme*48
	oVB := oFS + nfs*32
	oBL := oVB + nvb*32
	oTx := oBL + nbl*16
	bones := make([]mat, nb)
	done := make([]bool, nb)
	var bone func(i int) *mat
	bone = func(i int) *mat {
		if done[i] {
			return &bones[i]
		}
		done[i] = true
		o := oB + i*128
		t := vec{f32(d, o), f32(d, o+4), f32(d, o+8)}
		rx, ry, rz := float64(f32(d, o+16)), float64(f32(d, o+20)), float64(f32(d, o+24))
		par := int(int16(le.Uint16(d[o+28:])))
		s := vec{f32(d, o+32), f32(d, o+36), f32(d, o+40)}
		cx, sx, cy, sy, cz, sz := float32(math.Cos(rx)), float32(math.Sin(rx)), float32(math.Cos(ry)), float32(math.Sin(ry)), float32(math.Cos(rz)), float32(math.Sin(rz))
		X := mat{r: [3][3]float32{{1, 0, 0}, {0, cx, -sx}, {0, sx, cx}}}
		Y := mat{r: [3][3]float32{{cy, 0, sy}, {0, 1, 0}, {-sy, 0, cy}}}
		Z := mat{r: [3][3]float32{{cz, -sz, 0}, {sz, cz, 0}, {0, 0, 1}}}
		m := Z.mul(&X) // scale, X, Z, Y as in the game's own row-vector order
		m = Y.mul(&m)
		for i := 0; i < 3; i++ {
			for j := 0; j < 3; j++ {
				m.r[i][j] *= s[j]
			}
		}
		m.t = t
		if par >= 0 && par < nb {
			m = bone(par).mul(&m)
		}
		bones[i] = m
		return &bones[i]
	}
	for i := 0; i < nme; i++ {
		o := oMe + i*48
		weighted, mi, node, nbi := d[o] != 0, g(o+4), g(o+16), g(o+20)
		obi, nf, of, nv, ov := g(o+28), g(o+32), g(o+36), g(o+40), g(o+44)
		m := mesh{mat: wstr(d, g(oM+mi*32)), mtd: strings.ReplaceAll(wstr(d, g(oM+mi*32+4)), "\\", "/")}
		for k := 0; k < g(oM+mi*32+8); k++ {
			q := oTx + (g(oM+mi*32+12)+k)*32
			p := strings.ToLower(strings.ReplaceAll(wstr(d, g(q)), "\\", "/"))
			p = strings.TrimSuffix(path.Base(p), path.Ext(p))
			if m.own == "" && strings.Contains(strings.ToLower(wstr(d, g(q+4))), "albedo") && strings.HasSuffix(p, "_a") {
				m.own = p
			}
		}
		// face set: lod 0, no motion blur
		fs := -1
		for k := 0; k < nf; k++ {
			q := oFS + g(of+k*4)*32
			if le.Uint32(d[q:])&0x87000000 == 0 {
				fs = q
				break
			}
		}
		if fs < 0 {
			continue
		}
		strip, cnt, io, sz := d[fs+4] != 0, g(fs+8), data+g(fs+12), g(fs+24)
		if sz == 0 {
			sz = hidx
		}
		idx := make([]int32, 0, cnt)
		for k := 0; k < cnt; k++ {
			switch sz {
			case 16:
				idx = append(idx, int32(le.Uint16(d[io+k*2:])))
			case 32:
				idx = append(idx, i32(d, io+k*4))
			default:
				return nil, errors.New("index compressés")
			}
		}
		if strip {
			restart := int32(-1)
			if sz == 16 {
				restart = 0xffff
			}
			flip := false
			for k := 0; k+2 < len(idx); k++ {
				a, b, c := idx[k], idx[k+1], idx[k+2]
				if a == restart || b == restart || c == restart {
					flip = false
					continue
				}
				if a != b && b != c && a != c {
					if flip {
						m.index = append(m.index, c, b, a)
					} else {
						m.index = append(m.index, a, b, c)
					}
				}
				flip = !flip
			}
		} else {
			m.index = idx
		}
		vcount := g(oVB + g(ov)*32 + 12)
		m.pos = make([]vec, vcount)
		m.nrm = make([]vec, vcount)
		m.uv = make([][2]float32, vcount)
		nw := make([]int, vcount)
		bi := make([]int, vcount)
		for k := range bi {
			bi[k] = -1
		}
		gotUV := false
		for k := 0; k < nv; k++ {
			q := oVB + g(ov+k*4)*32
			lay, vs, vo := g(q+4), g(q+8), data+g(q+28)
			lc, lo := g(oBL+lay*16), g(oBL+lay*16+12)
			at := 0
			for z := 0; z < lc; z++ {
				ty, sem, si := g(lo+z*20+8), g(lo+z*20+12), g(lo+z*20+16)
				size := map[int]int{0: 4, 1: 8, 2: 12, 3: 16, 22: 8, 24: 8, 26: 8, 46: 8}[ty]
				if size == 0 {
					size = 4
				}
				for v := 0; v < vcount; v++ {
					p := vo + v*vs + at
					switch {
					case sem == 0 && si == 0 && (ty == 2 || ty == 3):
						m.pos[v] = vec{f32(d, p), f32(d, p+4), f32(d, p+8)}
					case sem == 3 && si == 0:
						if ty == 3 || ty == 2 {
							m.nrm[v] = vec{f32(d, p), f32(d, p+4), f32(d, p+8)}
						} else if ty == 18 || ty == 20 {
							m.nrm[v] = vec{float32(int8(d[p])) / 127, float32(int8(d[p+1])) / 127, float32(int8(d[p+2])) / 127}
							nw[v] = int(d[p+3])
						} else if size == 4 {
							m.nrm[v] = vec{(float32(d[p]) - 127) / 127, (float32(d[p+1]) - 127) / 127, (float32(d[p+2]) - 127) / 127}
							nw[v] = int(d[p+3])
						} else if size == 8 {
							for e := 0; e < 3; e++ {
								m.nrm[v][e] = float32(int16(le.Uint16(d[p+e*2:]))) / 32767
							}
							nw[v] = int(int16(le.Uint16(d[p+6:])))
						}
					case sem == 2 && si == 0:
						if size == 4 {
							bi[v] = int(d[p])
						} else {
							bi[v] = int(le.Uint16(d[p:]))
						}
					case sem == 5 && si == 0 && !gotUV:
						switch ty {
						case 1, 2, 3:
							m.uv[v] = [2]float32{f32(d, p), f32(d, p+4)}
						case 45, 46:
							m.uv[v] = [2]float32{half(le.Uint16(d[p:])), half(le.Uint16(d[p+2:]))}
						default:
							m.uv[v] = [2]float32{float32(int16(le.Uint16(d[p:]))) / 2048, float32(int16(le.Uint16(d[p+2:]))) / 2048}
						}
					}
				}
				if sem == 5 && si == 0 {
					gotUV = true
				}
				at += size
			}
		}
		if !weighted {
			for v := range m.pos {
				b := bi[v]
				if b < 0 {
					b = nw[v]
				}
				if nbi > 0 && b < nbi {
					b = g(obi + b*4)
				}
				if b < 0 || b >= nb {
					b = node
				}
				if b >= 0 && b < nb {
					M := bone(b)
					m.pos[v], m.nrm[v] = M.pt(m.pos[v]), M.dir(m.nrm[v])
				}
			}
		}
		out = append(out, m)
	}
	return
}

// readMATBIN returns the texture names (lower case, no extension) a material samples.
func readMATBIN(d []byte) (types, texs []string) {
	var err error
	defer guard(&err)
	np, ns := int(i32(d, 0x1c)), int(i32(d, 0x20))
	o := 0x38 + np*0x28
	for i := 0; i < ns; i++ {
		p := o + i*0x30
		t := strings.ToLower(strings.ReplaceAll(wstr(d, i64(d, p+8)), "\\", "/"))
		types = append(types, strings.ToLower(wstr(d, i64(d, p))))
		texs = append(texs, strings.TrimSuffix(path.Base(t), path.Ext(t)))
	}
	return
}

// ---- textures -------------------------------------------------------------

type tex struct {
	w, h int
	pix  []byte // rgba
}

func (t *tex) at(u, v float32) (r, g, b, a float32) {
	x, y := int(math.Floor(float64(u)*float64(t.w))), int(math.Floor(float64(v)*float64(t.h)))
	x, y = ((x%t.w)+t.w)%t.w, ((y%t.h)+t.h)%t.h
	p := t.pix[(y*t.w+x)*4:]
	return float32(p[0]) / 255, float32(p[1]) / 255, float32(p[2]) / 255, float32(p[3]) / 255
}

func decodeDDS(d []byte) (*tex, error) { return decodeDDSMax(d, 1024) }

func decodeDDSMax(d []byte, limit int) (t *tex, err error) {
	defer guard(&err)
	if !bytes.HasPrefix(d, []byte("DDS ")) {
		return nil, errors.New("DDS attendu")
	}
	h, w, off, f := int(i32(d, 12)), int(i32(d, 16)), 128, string(d[84:88])
	kind := 0
	switch f {
	case "DXT1":
		kind = 1
	case "DXT2", "DXT3":
		kind = 2
	case "DXT4", "DXT5":
		kind = 3
	case "ATI1", "BC4U":
		kind = 4
	case "DX10":
		switch dx := i32(d, 128); {
		case dx >= 70 && dx <= 72:
			kind = 1
		case dx >= 73 && dx <= 75:
			kind = 2
		case dx >= 76 && dx <= 78:
			kind = 3
		case dx >= 97 && dx <= 99:
			kind = 7
		case dx >= 79 && dx <= 81:
			kind = 4
		case dx >= 82 && dx <= 84:
			kind = 5
		case dx >= 27 && dx <= 29:
			kind = 32
		case dx >= 87 && dx <= 93:
			kind = 33
		}
		off = 148
	}
	bs := 16
	if kind == 1 || kind == 4 {
		bs = 8
	}
	// drop the mips that are larger than needed
	for (w > limit || h > limit) && i32(d, 28) > 1 {
		if kind >= 32 {
			off += w * h * 4
		} else {
			off += max(1, (w+3)/4) * max(1, (h+3)/4) * bs
		}
		w, h = max(1, w/2), max(1, h/2)
	}
	t = &tex{w, h, make([]byte, w*h*4)}
	if kind >= 32 {
		copy(t.pix, d[off:off+w*h*4])
		if kind == 33 {
			for i := 0; i < len(t.pix); i += 4 {
				t.pix[i], t.pix[i+2] = t.pix[i+2], t.pix[i]
			}
		}
		return
	}
	if kind == 0 {
		return nil, errors.New("format de texture " + f)
	}
	var px [16][4]byte
	for y := 0; y < h; y += 4 {
		for x := 0; x < w; x += 4 {
			b := d[off : off+bs]
			off += bs
			switch kind {
			case 1:
				bc1(b, &px, false)
			case 2:
				bc1(b[8:], &px, true)
				for i := range px {
					px[i][3] = b[i/2] >> (4 * uint(i&1)) & 15 * 17
				}
			case 3:
				bc1(b[8:], &px, true)
				bc4a(b, &px)
			case 4: // one channel
				bc4a(b, &px)
				for i := range px {
					v := px[i][3]
					px[i] = [4]byte{v, v, v, 255}
				}
			case 5: // two channels
				bc4a(b[8:], &px)
				var g [16]byte
				for i := range px {
					g[i] = px[i][3]
				}
				bc4a(b, &px)
				for i := range px {
					px[i] = [4]byte{px[i][3], g[i], 128, 255}
				}
			case 7:
				bc7(b, &px)
			}
			for j := 0; j < 4 && y+j < h; j++ {
				for i := 0; i < 4 && x+i < w; i++ {
					copy(t.pix[((y+j)*w+x+i)*4:], px[j*4+i][:])
				}
			}
		}
	}
	return
}

func bc1(b []byte, px *[16][4]byte, opaque bool) {
	c0, c1 := le.Uint16(b), le.Uint16(b[2:])
	e := func(c uint16) [4]int {
		r, g, b := int(c>>11), int(c>>5&63), int(c&31)
		return [4]int{r<<3 | r>>2, g<<2 | g>>4, b<<3 | b>>2, 255}
	}
	p := [4][4]int{e(c0), e(c1)}
	for i := 0; i < 3; i++ {
		if c0 > c1 || opaque {
			p[2][i], p[3][i] = (2*p[0][i]+p[1][i])/3, (p[0][i]+2*p[1][i])/3
		} else {
			p[2][i] = (p[0][i] + p[1][i]) / 2
		}
	}
	p[2][3] = 255
	if c0 > c1 || opaque {
		p[3][3] = 255
	}
	bits := le.Uint32(b[4:])
	for i := range px {
		q := p[bits>>(2*uint(i))&3]
		px[i] = [4]byte{byte(q[0]), byte(q[1]), byte(q[2]), byte(q[3])}
	}
}

func bc4a(b []byte, px *[16][4]byte) {
	a := [8]int{int(b[0]), int(b[1])}
	if a[0] > a[1] {
		for i := 1; i < 7; i++ {
			a[i+1] = ((7-i)*a[0] + i*a[1]) / 7
		}
	} else {
		for i := 1; i < 5; i++ {
			a[i+1] = ((5-i)*a[0] + i*a[1]) / 5
		}
		a[7] = 255
	}
	bits := le.Uint64(b) >> 16
	for i := range px {
		px[i][3] = byte(a[bits>>(3*uint(i))&7])
	}
}

// ---- renderer -------------------------------------------------------------

type drawMesh struct {
	*mesh
	tex, bump, metal *tex
}

const outW, outH, ss = 640, 800, 2

// render draws the meshes on a dark background, seen from the front and slightly to the side.
func render(ms []drawMesh, yaw float64) *image.RGBA {
	W, H := outW*ss, outH*ss
	cy, sy := float32(math.Cos(yaw)), float32(math.Sin(yaw))
	pitch := 0.10
	cp, sp := float32(math.Cos(pitch)), float32(math.Sin(pitch))
	view := func(p vec) vec {
		x, z := p[0]*cy+p[2]*sy, -p[0]*sy+p[2]*cy
		return vec{x, p[1]*cp - z*sp, p[1]*sp + z*cp}
	}
	var xs, ys []float32
	for _, m := range ms {
		used := make([]bool, len(m.pos))
		for _, i := range m.index {
			if int(i) < len(used) {
				used[i] = true
			}
		}
		for i := range m.pos {
			m.pos[i], m.nrm[i] = view(m.pos[i]), view(m.nrm[i]).norm()
			if used[i] {
				xs, ys = append(xs, m.pos[i][0]), append(ys, m.pos[i][1])
			}
		}
	}
	img := image.NewRGBA(image.Rect(0, 0, outW, outH))
	if len(xs) == 0 {
		return img
	}
	sort.Slice(xs, func(a, b int) bool { return xs[a] < xs[b] })
	sort.Slice(ys, func(a, b int) bool { return ys[a] < ys[b] })
	q := func(v []float32, f float64) float32 { return v[int(f*float64(len(v)-1))] }
	x0, x1, y0, y1 := q(xs, .012), q(xs, .988), q(ys, .003), q(ys, .997)
	scale := min(float32(W)*.90/(x1-x0), float32(H)*.92/(y1-y0))
	mx, my := (x0+x1)/2, (y0+y1)/2
	zb := make([]float32, W*H)
	for i := range zb {
		zb[i] = float32(math.Inf(1))
	}
	col := make([][3]float32, W*H)
	key, rim, fill := vec{-.45, .65, -.62}.norm(), vec{.75, .35, .55}.norm(), vec{.6, .1, -.8}.norm()
	for _, m := range ms {
		for k := 0; k+2 < len(m.index); k += 3 {
			ia, ib, ic := m.index[k], m.index[k+1], m.index[k+2]
			if int(max(ia, ib, ic)) >= len(m.pos) {
				continue
			}
			a, b, c := m.pos[ia], m.pos[ib], m.pos[ic]
			ax, ay := (a[0]-mx)*scale+float32(W)/2, float32(H)/2-(a[1]-my)*scale
			bx, by := (b[0]-mx)*scale+float32(W)/2, float32(H)/2-(b[1]-my)*scale
			cx, cy := (c[0]-mx)*scale+float32(W)/2, float32(H)/2-(c[1]-my)*scale
			area := (bx-ax)*(cy-ay) - (by-ay)*(cx-ax)
			if area == 0 || area != area {
				continue
			}
			var T, B vec // texture axes, for the relief map
			if m.bump != nil {
				ua, ub, uc := m.uv[ia], m.uv[ib], m.uv[ic]
				e1, e2 := b.sub(a), c.sub(a)
				du1, dv1, du2, dv2 := ub[0]-ua[0], ub[1]-ua[1], uc[0]-ua[0], uc[1]-ua[1]
				if det := du1*dv2 - du2*dv1; det != 0 {
					for i := range T {
						T[i], B[i] = (e1[i]*dv2-e2[i]*dv1)/det, (e2[i]*du1-e1[i]*du2)/det
					}
					T, B = T.norm(), B.norm()
				}
			}
			minx, maxx := max(0, int(min(ax, bx, cx))), min(W-1, int(max(ax, bx, cx))+1)
			miny, maxy := max(0, int(min(ay, by, cy))), min(H-1, int(max(ay, by, cy))+1)
			for y := miny; y <= maxy; y++ {
				for x := minx; x <= maxx; x++ {
					px, py := float32(x)+.5, float32(y)+.5
					w0 := ((bx-px)*(cy-py) - (by-py)*(cx-px)) / area
					w1 := ((cx-px)*(ay-py) - (cy-py)*(ax-px)) / area
					w2 := 1 - w0 - w1
					if w0 < 0 || w1 < 0 || w2 < 0 {
						continue
					}
					z := w0*a[2] + w1*b[2] + w2*c[2]
					i := y*W + x
					if z >= zb[i] {
						continue
					}
					base, met, gloss := [3]float32{.12, .115, .11}, float32(0), float32(.35)
					ua, ub, uc := m.uv[ia], m.uv[ib], m.uv[ic]
					tu, tv := w0*ua[0]+w1*ub[0]+w2*uc[0], w0*ua[1]+w1*ub[1]+w2*uc[1]
					if m.tex != nil {
						r, g, bl, al := m.tex.at(tu, tv)
						if al < .35 {
							continue
						}
						base = [3]float32{r * r, g * g, bl * bl} // to linear light
					}
					if m.metal != nil {
						met, _, _, _ = m.metal.at(tu, tv)
					}
					na, nb, nc := m.nrm[ia], m.nrm[ib], m.nrm[ic]
					n := vec{w0*na[0] + w1*nb[0] + w2*nc[0], w0*na[1] + w1*nb[1] + w2*nc[1], w0*na[2] + w1*nb[2] + w2*nc[2]}.norm()
					if n[2] > .25 {
						n = vec{-n[0], -n[1], -n[2]} // back of a cloth
					}
					if m.bump != nil {
						r, g, bl, _ := m.bump.at(tu, tv)
						r, g, gloss = r*2-1, g*2-1, bl
						k := float32(math.Sqrt(float64(max(.05, 1-r*r-g*g))))
						for i := range n {
							n[i] = n[i]*k + T[i]*r + B[i]*g
						}
						n = n.norm()
					}
					zb[i] = z
					dk, dr, df := max(0, n.dot(key)), max(0, n.dot(rim)), max(0, n.dot(fill))
					edge := 1 - max(0, -n[2])
					sky := .5 + .5*n[1]
					light := (.10 + .16*sky + 1.9*dk + .40*df) * (1 - .75*met)
					// highlight of the key light, plus a soft reflection of the sky for metal
					h := vec{key[0], key[1], key[2] - 1}.norm()
					sp := float32(math.Pow(float64(max(0, n.dot(h))), float64(6+60*gloss*gloss))) * (.5 + 2.5*gloss)
					refl := met * (.25 + .9*sky*sky + sp*1.6)
					sp *= .05 * (1 - met)
					rimv := dr * edge * edge * .10
					col[i] = [3]float32{base[0]*(light*1.04+refl) + sp + rimv*.6, base[1]*(light+refl) + sp + rimv*.75, base[2]*(light*.97+refl) + sp + rimv}
				}
			}
		}
	}
	// exposure from the picture itself, so that black armour stays readable
	var lum []float32
	for i, z := range zb {
		if !math.IsInf(float64(z), 1) && i%7 == 0 {
			lum = append(lum, col[i][0]*.3+col[i][1]*.6+col[i][2]*.1)
		}
	}
	exp := float32(1)
	if len(lum) > 0 {
		sort.Slice(lum, func(a, b int) bool { return lum[a] < lum[b] })
		exp = min(7, max(.5, .25/(lum[len(lum)*92/100]+.004)))
	}
	tone := func(v float32) float32 {
		v *= exp
		return float32(math.Pow(float64(v/(v+.62)*1.2), 1/2.1))
	}
	for y := 0; y < outH; y++ {
		for x := 0; x < outW; x++ {
			dx, dy := float64(x)/outW-.5, float64(y)/outH-.42
			g := float32(math.Max(0, 1-1.5*math.Hypot(dx, dy*.9)))
			bg := [3]float32{.055 + .075*g, .075 + .095*g, .105 + .125*g}
			var s [3]float32
			for j := 0; j < ss; j++ {
				for i := 0; i < ss; i++ {
					k := (y*ss+j)*W + x*ss + i
					for c := range s {
						if math.IsInf(float64(zb[k]), 1) {
							s[c] += bg[c]
						} else {
							s[c] += min(1, tone(col[k][c]))
						}
					}
				}
			}
			f := func(v float32) uint8 { return uint8(max(0, min(255, v/(ss*ss)*255+.5))) }
			img.SetRGBA(x, y, color.RGBA{f(s[0]), f(s[1]), f(s[2]), 255})
		}
	}
	return img
}

func jpg(m image.Image) []byte {
	var b bytes.Buffer
	jpeg.Encode(&b, m, &jpeg.Options{Quality: 85})
	return b.Bytes()
}
