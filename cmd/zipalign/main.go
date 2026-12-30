// Command zipalign aligns the stored entries of a zip file, as the
// Android SDK's zipalign does for an APK: it is used by android/build.sh
// where the SDK's build-tools lack zipalign (Termux on a phone), and its
// output is byte-identical to `zipalign -f -p 4 IN OUT` from build-tools
// 37.0.0, so a phone build matches a desktop one.
//
//	go run ./cmd/zipalign [-f] [-p] 4 IN.apk OUT.apk
//
// Each stored (uncompressed) entry's data starts at a multiple of the
// alignment (4), or of 4 KiB for a stored .so with -p (as the SDK tool), so Android can
// map native libraries straight from the APK. Padding goes as zero bytes
// at the end of the entry's local extra field. Compressed entries,
// central-directory records and the archive comment are copied
// unchanged, with offsets fixed up. Entries are kept in their order.
package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
)

func main() {
	force := flag.Bool("f", false, "overwrite OUT if it exists")
	pageAlign := flag.Bool("p", false, "align stored .so files to 4 KiB pages")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: zipalign [-f] [-p] ALIGNMENT IN.zip OUT.zip")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() != 3 {
		flag.Usage()
		os.Exit(2)
	}
	alignment, err := strconv.Atoi(flag.Arg(0))
	if err != nil || alignment < 1 || alignment > 65536 {
		fatal(fmt.Errorf("bad alignment %q", flag.Arg(0)))
	}
	in, err := os.ReadFile(flag.Arg(1))
	if err != nil {
		fatal(err)
	}
	out, err := align(in, alignment, *pageAlign)
	if err != nil {
		fatal(fmt.Errorf("%s: %w", flag.Arg(1), err))
	}
	mode := os.O_WRONLY | os.O_CREATE | os.O_TRUNC
	if !*force {
		mode |= os.O_EXCL
	}
	f, err := os.OpenFile(flag.Arg(2), mode, 0o644)
	if err != nil {
		fatal(err)
	}
	if _, err := f.Write(out); err != nil {
		f.Close()
		fatal(err)
	}
	if err := f.Close(); err != nil {
		fatal(err)
	}
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "zipalign:", err)
	os.Exit(1)
}

const (
	sigLocal   = 0x04034b50
	sigCentral = 0x02014b50
	sigEnd     = 0x06054b50
	localLen   = 30
	centralLen = 46
	endLen     = 22
	soPage     = 4096
	maxEntries = 1 << 16
)

var le = binary.LittleEndian

// align returns zip file z with its stored entries aligned. It accepts
// only what an APK build writes: no zip64, no multi-disk archives, no
// data descriptors after stored entries, entries in central-directory
// order without gaps or overlaps.
func align(z []byte, alignment int, pageAlign bool) ([]byte, error) {
	end, err := findEnd(z)
	if err != nil {
		return nil, err
	}
	disk, cdDisk := le.Uint16(z[end+4:]), le.Uint16(z[end+6:])
	n, total := int(le.Uint16(z[end+8:])), int(le.Uint16(z[end+10:]))
	cdSize, cdOff := int(le.Uint32(z[end+12:])), int(le.Uint32(z[end+16:]))
	if disk != 0 || cdDisk != 0 || n != total {
		return nil, errors.New("multi-disk archives are not supported")
	}
	if n == 0xffff || cdOff == 0xffffffff || cdSize == 0xffffffff {
		return nil, errors.New("zip64 is not supported")
	}
	if cdOff > end || cdSize != end-cdOff {
		return nil, errors.New("bad central directory bounds")
	}
	if n > maxEntries {
		return nil, errors.New("too many entries")
	}

	var out, cd bytes.Buffer
	out.Grow(len(z) + n*8)
	next := 0 // where the next local header must start
	p := cdOff
	for i := 0; i < n; i++ {
		if p+centralLen > end || le.Uint32(z[p:]) != sigCentral {
			return nil, fmt.Errorf("entry %d: bad central directory record", i)
		}
		flags := le.Uint16(z[p+8:])
		method := le.Uint16(z[p+10:])
		csize := int(le.Uint32(z[p+20:]))
		nameLen := int(le.Uint16(z[p+28:]))
		extraLen := int(le.Uint16(z[p+30:]))
		commentLen := int(le.Uint16(z[p+32:]))
		lho := int(le.Uint32(z[p+42:]))
		recLen := centralLen + nameLen + extraLen + commentLen
		if p+recLen > end {
			return nil, fmt.Errorf("entry %d: central directory record overruns", i)
		}
		name := string(z[p+centralLen : p+centralLen+nameLen])
		if csize == 0xffffffff || lho == 0xffffffff {
			return nil, errors.New("zip64 is not supported")
		}
		if lho != next {
			return nil, fmt.Errorf("%s: entries out of order or with gaps", name)
		}
		if lho+localLen > cdOff || le.Uint32(z[lho:]) != sigLocal {
			return nil, fmt.Errorf("%s: bad local header", name)
		}
		lNameLen := int(le.Uint16(z[lho+26:]))
		lExtraLen := int(le.Uint16(z[lho+28:]))
		dataOff := lho + localLen + lNameLen + lExtraLen
		dataEnd := dataOff + csize
		if dataEnd > cdOff || dataEnd < dataOff {
			return nil, fmt.Errorf("%s: data overruns", name)
		}
		descLen := 0
		if flags&0x8 != 0 {
			if method == 0 {
				return nil, fmt.Errorf("%s: data descriptor on a stored entry", name)
			}
			descLen = descriptorLen(z[dataEnd:cdOff])
			if descLen == 0 {
				return nil, fmt.Errorf("%s: bad data descriptor", name)
			}
		}
		next = dataEnd + descLen

		pad := 0
		if method == 0 {
			a := alignment
			if pageAlign && strings.HasSuffix(name, ".so") {
				a = soPage
			}
			pad = (a - (out.Len()+localLen+lNameLen+lExtraLen)%a) % a
			if lExtraLen+pad > 0xffff {
				return nil, fmt.Errorf("%s: no room for padding", name)
			}
		}

		// The local header with its extra field grown by pad zero bytes.
		newLHO := out.Len()
		if newLHO > 0xfffffffe-len(z) { // keep offsets in 32 bits
			return nil, errors.New("archive too large")
		}
		hdr := make([]byte, localLen)
		copy(hdr, z[lho:lho+localLen])
		le.PutUint16(hdr[28:], uint16(lExtraLen+pad))
		out.Write(hdr)
		out.Write(z[lho+localLen : dataOff])
		out.Write(make([]byte, pad))
		out.Write(z[dataOff:next])

		rec := make([]byte, recLen)
		copy(rec, z[p:p+recLen])
		le.PutUint32(rec[42:], uint32(newLHO))
		cd.Write(rec)
		p += recLen
	}
	if next != cdOff || p != end {
		return nil, errors.New("unexpected bytes between entries and central directory")
	}
	newCDOff := out.Len()
	out.Write(cd.Bytes())
	tail := make([]byte, len(z)-end)
	copy(tail, z[end:])
	le.PutUint32(tail[16:], uint32(newCDOff))
	out.Write(tail)
	return out.Bytes(), nil
}

// findEnd returns the offset of the end-of-central-directory record: the
// last one whose comment reaches exactly the end of the file.
func findEnd(z []byte) (int, error) {
	if len(z) < endLen {
		return 0, errors.New("not a zip file")
	}
	min := len(z) - endLen - 0xffff
	if min < 0 {
		min = 0
	}
	for i := len(z) - endLen; i >= min; i-- {
		if le.Uint32(z[i:]) == sigEnd && i+endLen+int(le.Uint16(z[i+20:])) == len(z) {
			return i, nil
		}
	}
	return 0, errors.New("no end of central directory record")
}

// descriptorLen returns the length of the data descriptor at the start
// of b (with or without its optional signature), or 0.
func descriptorLen(b []byte) int {
	if len(b) >= 16 && le.Uint32(b) == 0x08074b50 {
		return 16
	}
	if len(b) >= 12 {
		return 12
	}
	return 0
}
