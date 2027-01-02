package ui

// The file chooser of a page in a tab process: the browser's dialog
// (filedialogs.go chooseFiles), the files then streamed to the tab
// (tabproc/host filechooser.go).

import (
	"browser/engine"
	"browser/tabproc/host"
)

func (p *remotePage) chooseFiles(r host.ChooseFilesRequest) []host.ChosenFile {
	if p.cfg.OnChooseFiles == nil {
		return nil
	}
	got := make(chan []engine.ChosenFile, 1)
	p.cfg.OnChooseFiles(engine.FileChooserRequest{Multiple: r.Multiple, Directory: r.Directory, Accept: r.Accept, Origin: r.Origin,
		Reply: func(files []engine.ChosenFile) {
			select {
			case got <- files:
			default: // only the first reply counts
			}
		}})
	var files []engine.ChosenFile
	select {
	case files = <-got:
	case <-r.Done:
		return nil
	case <-p.closedCh():
		return nil
	}
	out := make([]host.ChosenFile, len(files))
	for i, f := range files {
		out[i] = host.ChosenFile{Name: f.Name, Type: f.Type, RelativePath: f.RelativePath, Data: f.Data, LastModified: f.LastModified}
	}
	return out
}
