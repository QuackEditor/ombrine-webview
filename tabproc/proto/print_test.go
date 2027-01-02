package proto

import (
	"strconv"
	"testing"
)

// TestPrintHeadHoldsAnHonestSave: the head must hold the metadata of the
// largest save and print an honest document can produce.
func TestPrintHeadHoldsAnHonestSave(t *testing.T) {
	// 1,500 files of a 255-byte name in JSON: {"Name":"...","Size":12345678},
	save := make([]byte, 0, 1<<20)
	for range 1500 {
		save = append(save, `{"Name":"`...)
		save = append(save, make([]byte, 255)...)
		save = append(save, `","Size":12345678},`...)
	}
	if len(save) >= MaxPrintJSON {
		t.Fatalf("the head of %d bytes does not fit MaxPrintJSON %d", len(save), MaxPrintJSON)
	}
	if EncodePrintHead(save) == nil {
		t.Fatal("the head of a 1,500-resource save refused")
	}
	// every page index of a 100,000-page document
	pages := make([]byte, 0, 1<<20)
	for i := range 100000 {
		pages = append(pages, []byte(strconv.Itoa(i)+",")...)
	}
	if EncodePrintHead(pages) == nil {
		t.Fatal("the Selected list of a 100,000-page print refused")
	}
	if EncodePrintHead(make([]byte, MaxPrintJSON+1)) != nil {
		t.Error("an oversized head accepted")
	}
	if EncodePrintHead(make([]byte, MaxPrintJSON)) == nil {
		t.Error("a head of exactly MaxPrintJSON refused")
	}
}
