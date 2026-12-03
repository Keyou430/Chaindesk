package qrcode

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
)

// Pure-Go ISO/IEC 18004 QR Code (Versions 1..20, ECC Level L, Byte Mode) PNG Encoder & Grid Image Decoder.
// Enables 100% offline QR image generation & screenshot/file import across Desktop and Android JNI.

type versionSpec struct {
	version        int
	totalCodewords int
	ecPerBlock     int
	group1Blocks   int
	group1Data     int
	group2Blocks   int
	group2Data     int
	alignCenters   []int
}

var levelLSpecs = []versionSpec{
	{1, 26, 7, 1, 19, 0, 0, nil},
	{2, 44, 10, 1, 34, 0, 0, []int{6, 18}},
	{3, 70, 15, 1, 55, 0, 0, []int{6, 22}},
	{4, 100, 20, 1, 80, 0, 0, []int{6, 26}},
	{5, 134, 26, 1, 108, 0, 0, []int{6, 30}},
	{6, 172, 18, 2, 68, 0, 0, []int{6, 34}},
	{7, 196, 20, 2, 78, 0, 0, []int{6, 22, 38}},
	{8, 242, 24, 2, 97, 0, 0, []int{6, 24, 42}},
	{9, 292, 30, 2, 116, 0, 0, []int{6, 26, 46}},
	{10, 346, 18, 2, 68, 2, 69, []int{6, 28, 50}},
	{11, 404, 20, 4, 81, 0, 0, []int{6, 30, 54}},
	{12, 466, 24, 2, 92, 2, 93, []int{6, 32, 58}},
	{13, 532, 26, 4, 107, 0, 0, []int{6, 34, 62}},
	{14, 581, 30, 3, 115, 1, 116, []int{6, 26, 46, 66}},
	{15, 655, 22, 5, 87, 1, 88, []int{6, 26, 48, 70}},
	{16, 733, 24, 5, 98, 1, 99, []int{6, 26, 50, 74}},
	{17, 815, 28, 1, 107, 5, 108, []int{6, 30, 54, 78}},
	{18, 901, 30, 5, 120, 1, 121, []int{6, 30, 56, 82}},
	{19, 991, 28, 3, 113, 4, 114, []int{6, 30, 58, 86}},
	{20, 1085, 28, 3, 107, 5, 108, []int{6, 34, 62, 90}},
}

func (s versionSpec) dataCapacity() int {
	return s.group1Blocks*s.group1Data + s.group2Blocks*s.group2Data
}

func (s versionSpec) size() int {
	return 17 + 4*s.version
}

// EncodePNG encodes UTF-8 text (up to ~850 bytes, covering Share URIs and compact configs) into a QR PNG image.
func EncodePNG(text string, modulePixels int) ([]byte, error) {
	payload := []byte(text)
	if len(payload) == 0 {
		return nil, errors.New("QR_TEXT_EMPTY")
	}
	if modulePixels < 2 || modulePixels > 24 {
		modulePixels = 6
	}

	var spec *versionSpec
	for i := range levelLSpecs {
		s := &levelLSpecs[i]
		headerBits := 4 + charCountBits(s.version)
		neededBytes := (headerBits + len(payload)*8 + 7) / 8
		if neededBytes <= s.dataCapacity() {
			spec = s
			break
		}
	}
	if spec == nil {
		return nil, errors.New("QR_PAYLOAD_TOO_LARGE")
	}

	dataWords := encodeByteModeCodewords(payload, *spec)
	finalWords := interleaveWithECC(dataWords, *spec)
	grid, reserved := buildFunctionPatterns(*spec)
	placeDataBits(grid, reserved, finalWords, spec.size())

	// Apply Mask 0: (row + col) % 2 == 0
	const maskID = 0
	for r := 0; r < spec.size(); r++ {
		for c := 0; c < spec.size(); c++ {
			if !reserved[r][c] && (r+c)%2 == 0 {
				grid[r][c] = !grid[r][c]
			}
		}
	}
	writeFormatAndVersionBits(grid, *spec, maskID)

	const quiet = 4
	dim := (spec.size() + 2*quiet) * modulePixels
	img := image.NewGray(image.Rect(0, 0, dim, dim))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	for r := 0; r < spec.size(); r++ {
		for c := 0; c < spec.size(); c++ {
			if !grid[r][c] {
				continue
			}
			y0 := (r + quiet) * modulePixels
			x0 := (c + quiet) * modulePixels
			for dy := 0; dy < modulePixels; dy++ {
				for dx := 0; dx < modulePixels; dx++ {
					img.SetGray(x0+dx, y0+dy, color.Gray{Y: 0})
				}
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, errors.New("QR_PNG_ENCODE_FAILED")
	}
	return buf.Bytes(), nil
}

// DecodeImage decodes an upright QR code from PNG, JPEG, or GIF image bytes.
func DecodeImage(imageBytes []byte) (string, error) {
	img, _, err := image.Decode(bytes.NewReader(imageBytes))
	if err != nil {
		return "", errors.New("QR_IMAGE_DECODE_FAILED")
	}
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w < 21 || h < 21 || w > 4096 || h > 4096 {
		return "", errors.New("QR_IMAGE_DIMENSIONS_INVALID")
	}

	// Otsu/midpoint binarization
	var minL, maxL uint32 = 255, 0
	luma := make([]uint8, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r, g, b, _ := img.At(bounds.Min.X+x, bounds.Min.Y+y).RGBA()
			lum := uint8((299*(r>>8) + 587*(g>>8) + 114*(b>>8)) / 1000)
			luma[y*w+x] = lum
			if uint32(lum) < minL {
				minL = uint32(lum)
			}
			if uint32(lum) > maxL {
				maxL = uint32(lum)
			}
		}
	}
	threshold := uint8((minL + maxL) / 2)
	isDark := func(x, y int) bool {
		return luma[y*w+x] <= threshold
	}

	// Bounding box of dark QR symbol
	minX, minY, maxX, maxY := w, h, -1, -1
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if isDark(x, y) {
				if x < minX {
					minX = x
				}
				if y < minY {
					minY = y
				}
				if x > maxX {
					maxX = x
				}
				if y > maxY {
					maxY = y
				}
			}
		}
	}
	if maxX <= minX || maxY <= minY {
		return "", errors.New("QR_NOT_FOUND")
	}

	// Estimate module width from top-left finder pattern border run (7 modules wide)
	runLen := 0
	for x := minX; x <= maxX && isDark(x, minY); x++ {
		runLen++
	}
	if runLen < 7 {
		return "", errors.New("QR_FINDER_NOT_FOUND")
	}
	modFloat := float64(runLen) / 7.0
	symbolPx := float64(maxX - minX + 1)
	approxModules := int((symbolPx / modFloat) + 0.5)
	version := (approxModules - 17 + 2) / 4
	if version < 1 || version > 40 {
		return "", errors.New("QR_VERSION_UNSUPPORTED")
	}
	gridSize := 17 + 4*version
	stepX := float64(maxX-minX+1) / float64(gridSize)
	stepY := float64(maxY-minY+1) / float64(gridSize)

	grid := make([][]bool, gridSize)
	for r := 0; r < gridSize; r++ {
		grid[r] = make([]bool, gridSize)
		sy := minY + int((float64(r)+0.5)*stepY)
		if sy >= h {
			sy = h - 1
		}
		for c := 0; c < gridSize; c++ {
			sx := minX + int((float64(c)+0.5)*stepX)
			if sx >= w {
				sx = w - 1
			}
			grid[r][c] = isDark(sx, sy)
		}
	}

	return extractPayloadFromGrid(grid, version)
}

func extractPayloadFromGrid(grid [][]bool, version int) (string, error) {
	size := 17 + 4*version
	// Read 15-bit format info around top-left finder pattern
	var rawFmt int
	coords := [][2]int{
		{8, 0}, {8, 1}, {8, 2}, {8, 3}, {8, 4}, {8, 5}, {8, 7}, {8, 8},
		{7, 8}, {5, 8}, {4, 8}, {3, 8}, {2, 8}, {1, 8}, {0, 8},
	}
	for i := 14; i >= 0; i-- {
		rawFmt <<= 1
		if grid[coords[i][0]][coords[i][1]] {
			rawFmt |= 1
		}
	}
	unmaskedFmt := rawFmt ^ 0x5412
	eccBits := (unmaskedFmt >> 13) & 0x3
	maskID := (unmaskedFmt >> 10) & 0x7

	reserved := buildReservedMap(version)
	for r := 0; r < size; r++ {
		for c := 0; c < size; c++ {
			if !reserved[r][c] && maskPredicate(maskID, r, c) {
				grid[r][c] = !grid[r][c]
			}
		}
	}

	rawBytes := readCodewordsFromGrid(grid, reserved, size)
	dataBytes := deinterleaveCodewords(rawBytes, version, eccBits)
	return decodeDataSegment(dataBytes, version)
}

func maskPredicate(maskID, r, c int) bool {
	switch maskID {
	case 0:
		return (r+c)%2 == 0
	case 1:
		return r%2 == 0
	case 2:
		return c%3 == 0
	case 3:
		return (r+c)%3 == 0
	case 4:
		return (r/2+c/3)%2 == 0
	case 5:
		return (r*c)%2+(r*c)%3 == 0
	case 6:
		return ((r*c)%2+(r*c)%3)%2 == 0
	case 7:
		return ((r+c)%2+(r*c)%3)%2 == 0
	default:
		return false
	}
}

func charCountBits(version int) int {
	if version <= 9 {
		return 8
	}
	return 16
}

func encodeByteModeCodewords(payload []byte, spec versionSpec) []byte {
	var bits []bool
	appendBits := func(val int, count int) {
		for i := count - 1; i >= 0; i-- {
			bits = append(bits, ((val>>i)&1) == 1)
		}
	}
	appendBits(0b0100, 4) // Byte mode
	appendBits(len(payload), charCountBits(spec.version))
	for _, b := range payload {
		appendBits(int(b), 8)
	}
	capBits := spec.dataCapacity() * 8
	for i := 0; i < 4 && len(bits) < capBits; i++ {
		bits = append(bits, false)
	}
	for len(bits)%8 != 0 {
		bits = append(bits, false)
	}
	out := make([]byte, 0, spec.dataCapacity())
	for i := 0; i < len(bits); i += 8 {
		var b byte
		for j := 0; j < 8; j++ {
			b <<= 1
			if bits[i+j] {
				b |= 1
			}
		}
		out = append(out, b)
	}
	pads := []byte{0xEC, 0x11}
	for idx := 0; len(out) < spec.dataCapacity(); idx++ {
		out = append(out, pads[idx%2])
	}
	return out
}

func interleaveWithECC(data []byte, spec versionSpec) []byte {
	var dataBlocks, ecBlocks [][]byte
	offset := 0
	gen := rsGeneratorPoly(spec.ecPerBlock)
	for i := 0; i < spec.group1Blocks; i++ {
		blk := data[offset : offset+spec.group1Data]
		offset += spec.group1Data
		dataBlocks = append(dataBlocks, blk)
		ecBlocks = append(ecBlocks, rsRemainder(blk, gen))
	}
	for i := 0; i < spec.group2Blocks; i++ {
		blk := data[offset : offset+spec.group2Data]
		offset += spec.group2Data
		dataBlocks = append(dataBlocks, blk)
		ecBlocks = append(ecBlocks, rsRemainder(blk, gen))
	}
	out := make([]byte, 0, spec.totalCodewords)
	maxDataLen := spec.group1Data
	if spec.group2Data > maxDataLen {
		maxDataLen = spec.group2Data
	}
	for col := 0; col < maxDataLen; col++ {
		for _, blk := range dataBlocks {
			if col < len(blk) {
				out = append(out, blk[col])
			}
		}
	}
	for col := 0; col < spec.ecPerBlock; col++ {
		for _, blk := range ecBlocks {
			out = append(out, blk[col])
		}
	}
	return out
}

func deinterleaveCodewords(codewords []byte, version int, eccBits int) []byte {
	// ECC indicator: 01 = L (index 0)
	if eccBits == 0b01 && version >= 1 && version <= len(levelLSpecs) {
		spec := levelLSpecs[version-1]
		totalBlocks := spec.group1Blocks + spec.group2Blocks
		if totalBlocks == 1 && len(codewords) >= spec.group1Data {
			return codewords[:spec.group1Data]
		}
		blocks := make([][]byte, totalBlocks)
		for i := 0; i < spec.group1Blocks; i++ {
			blocks[i] = make([]byte, spec.group1Data)
		}
		for i := 0; i < spec.group2Blocks; i++ {
			blocks[spec.group1Blocks+i] = make([]byte, spec.group2Data)
		}
		maxCol := spec.group1Data
		if spec.group2Data > maxCol {
			maxCol = spec.group2Data
		}
		idx := 0
		for col := 0; col < maxCol; col++ {
			for b := 0; b < totalBlocks; b++ {
				if col < len(blocks[b]) && idx < len(codewords) {
					blocks[b][col] = codewords[idx]
					idx++
				}
			}
		}
		var out []byte
		for _, blk := range blocks {
			out = append(out, blk...)
		}
		return out
	}
	return codewords
}

func decodeDataSegment(data []byte, version int) (string, error) {
	readBits := func(bitPos *int, n int) (int, bool) {
		if *bitPos+n > len(data)*8 {
			return 0, false
		}
		val := 0
		for i := 0; i < n; i++ {
			byteIdx := (*bitPos + i) / 8
			bitIdx := 7 - ((*bitPos + i) % 8)
			val = (val << 1) | int((data[byteIdx]>>bitIdx)&1)
		}
		*bitPos += n
		return val, true
	}
	pos := 0
	var out bytes.Buffer
	for {
		mode, ok := readBits(&pos, 4)
		if !ok || mode == 0 {
			break
		}
		if mode != 0b0100 {
			return "", errors.New("QR_SEGMENT_MODE_UNSUPPORTED")
		}
		count, ok := readBits(&pos, charCountBits(version))
		if !ok || count < 0 {
			return "", errors.New("QR_SEGMENT_CORRUPT")
		}
		for i := 0; i < count; i++ {
			b, ok := readBits(&pos, 8)
			if !ok {
				return "", errors.New("QR_SEGMENT_TRUNCATED")
			}
			out.WriteByte(byte(b))
		}
	}
	if out.Len() == 0 {
		return "", errors.New("QR_PAYLOAD_EMPTY")
	}
	return out.String(), nil
}

func buildFunctionPatterns(spec versionSpec) ([][]bool, [][]bool) {
	size := spec.size()
	grid := make([][]bool, size)
	reserved := make([][]bool, size)
	for i := 0; i < size; i++ {
		grid[i] = make([]bool, size)
		reserved[i] = make([]bool, size)
	}
	drawFinder := func(r0, c0 int) {
		for dr := -1; dr <= 7; dr++ {
			for dc := -1; dc <= 7; dc++ {
				r, c := r0+dr, c0+dc
				if r < 0 || r >= size || c < 0 || c >= size {
					continue
				}
				reserved[r][c] = true
				inOuter := dr >= 0 && dr <= 6 && dc >= 0 && dc <= 6
				onBorder := dr == 0 || dr == 6 || dc == 0 || dc == 6
				inInner := dr >= 2 && dr <= 4 && dc >= 2 && dc <= 4
				grid[r][c] = inOuter && (onBorder || inInner)
			}
		}
	}
	drawFinder(0, 0)
	drawFinder(0, size-7)
	drawFinder(size-7, 0)

	for i := 8; i < size-8; i++ {
		reserved[6][i], reserved[i][6] = true, true
		grid[6][i], grid[i][6] = i%2 == 0, i%2 == 0
	}

	for _, r := range spec.alignCenters {
		for _, c := range spec.alignCenters {
			if (r == 6 && c == 6) || (r == 6 && c == size-7) || (r == size-7 && c == 6) {
				continue
			}
			for dr := -2; dr <= 2; dr++ {
				for dc := -2; dc <= 2; dc++ {
					reserved[r+dr][c+dc] = true
					grid[r+dr][c+dc] = dr == -2 || dr == 2 || dc == -2 || dc == 2 || (dr == 0 && dc == 0)
				}
			}
		}
	}

	// Reserve format info & dark module
	for i := 0; i <= 8; i++ {
		if i < size {
			reserved[8][i] = true
			reserved[i][8] = true
		}
	}
	for i := 0; i < 8; i++ {
		reserved[8][size-1-i] = true
		reserved[size-1-i][8] = true
	}
	grid[size-8][8] = true
	reserved[size-8][8] = true

	if spec.version >= 7 {
		for i := 0; i < 6; i++ {
			for j := 0; j < 3; j++ {
				reserved[i][size-11+j] = true
				reserved[size-11+j][i] = true
			}
		}
	}
	return grid, reserved
}

func buildReservedMap(version int) [][]bool {
	if version >= 1 && version <= len(levelLSpecs) {
		_, res := buildFunctionPatterns(levelLSpecs[version-1])
		return res
	}
	size := 17 + 4*version
	res := make([][]bool, size)
	for i := range res {
		res[i] = make([]bool, size)
	}
	return res
}

func placeDataBits(grid, reserved [][]bool, codewords []byte, size int) {
	bitIdx := 0
	totalBits := len(codewords) * 8
	up := true
	for right := size - 1; right >= 1; right -= 2 {
		if right == 6 {
			right = 5
		}
		for vert := 0; vert < size; vert++ {
			r := vert
			if up {
				r = size - 1 - vert
			}
			for j := 0; j < 2; j++ {
				c := right - j
				if reserved[r][c] {
					continue
				}
				if bitIdx < totalBits {
					grid[r][c] = ((codewords[bitIdx/8] >> (7 - (bitIdx % 8))) & 1) == 1
					bitIdx++
				}
			}
		}
		up = !up
	}
}

func readCodewordsFromGrid(grid, reserved [][]bool, size int) []byte {
	var bits []bool
	up := true
	for right := size - 1; right >= 1; right -= 2 {
		if right == 6 {
			right = 5
		}
		for vert := 0; vert < size; vert++ {
			r := vert
			if up {
				r = size - 1 - vert
			}
			for j := 0; j < 2; j++ {
				c := right - j
				if !reserved[r][c] {
					bits = append(bits, grid[r][c])
				}
			}
		}
		up = !up
	}
	out := make([]byte, len(bits)/8)
	for i := range out {
		var b byte
		for j := 0; j < 8; j++ {
			b = (b << 1)
			if bits[i*8+j] {
				b |= 1
			}
		}
		out[i] = b
	}
	return out
}

func writeFormatAndVersionBits(grid [][]bool, spec versionSpec, maskID int) {
	size := spec.size()
	// ECC Level L = 01
	data := (0b01 << 3) | maskID
	rem := data
	for i := 0; i < 10; i++ {
		rem = (rem << 1) ^ ((rem >> 9) * 0x537)
	}
	bits := ((data << 10) | rem) ^ 0x5412

	getBit := func(i int) bool { return ((bits >> i) & 1) == 1 }
	for i := 0; i <= 5; i++ {
		grid[8][i] = getBit(i)
	}
	grid[8][7] = getBit(6)
	grid[8][8] = getBit(7)
	grid[7][8] = getBit(8)
	for i := 9; i < 15; i++ {
		grid[14-i][8] = getBit(i)
	}
	for i := 0; i < 8; i++ {
		grid[8][size-1-i] = getBit(i)
	}
	for i := 8; i < 15; i++ {
		grid[size-15+i][8] = getBit(i)
	}
	grid[size-8][8] = true

	if spec.version >= 7 {
		vRem := spec.version
		for i := 0; i < 12; i++ {
			vRem = (vRem << 1) ^ ((vRem >> 11) * 0x1F25)
		}
		vBits := (spec.version << 12) | vRem
		for i := 0; i < 18; i++ {
			bit := ((vBits >> i) & 1) == 1
			r, c := i/3, size-11+(i%3)
			grid[r][c] = bit
			grid[c][r] = bit
		}
	}
}

func gfMul(x, y byte) byte {
	var z byte
	for i := 7; i >= 0; i-- {
		z = (z << 1) ^ ((z >> 7) * 0x1D)
		if ((y >> i) & 1) != 0 {
			z ^= x
		}
	}
	return z
}

func rsGeneratorPoly(degree int) []byte {
	poly := []byte{1}
	root := byte(1)
	for i := 0; i < degree; i++ {
		next := make([]byte, len(poly)+1)
		for j, coeff := range poly {
			next[j] ^= coeff
			next[j+1] ^= gfMul(coeff, root)
		}
		poly = next
		root = gfMul(root, 0x02)
	}
	return poly[1:]
}

func rsRemainder(data []byte, gen []byte) []byte {
	rem := make([]byte, len(gen))
	for _, b := range data {
		factor := b ^ rem[0]
		copy(rem, rem[1:])
		rem[len(rem)-1] = 0
		for i, g := range gen {
			rem[i] ^= gfMul(g, factor)
		}
	}
	return rem
}
