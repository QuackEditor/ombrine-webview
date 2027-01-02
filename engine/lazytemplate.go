package engine

import (
	"errors"
	htmltemplate "html/template"
	"io"
	"sync"
)

// lazyTmpl is an internal page's template, parsed on first use: parsed
// at start-up, the 43 of them held about 4 MB in every process, tab
// processes included, most of which never show an internal page.
type lazyTmpl struct {
	get   func() *htmltemplate.Template
	parse func() *htmltemplate.Template
}

// allLazyTemplates lets a test parse every one (a parse error panics
// on first use, no longer at start-up).
var allLazyTemplates []lazyTmpl

func lazyTemplate(parse func() *htmltemplate.Template) lazyTmpl {
	// The embedded engine has no internal pages. Drop their template
	// constructors here so the linker can discard the HTML and handlers.
	if embeddedBuild {
		return lazyTmpl{}
	}
	l := lazyTmpl{sync.OnceValue(parse), parse}
	allLazyTemplates = append(allLazyTemplates, l)
	return l
}

func (l lazyTmpl) Execute(w io.Writer, data any) error {
	if embeddedBuild {
		return errors.ErrUnsupported
	}
	return l.get().Execute(w, data)
}

func (l lazyTmpl) ExecuteTemplate(w io.Writer, name string, data any) error {
	if embeddedBuild {
		return errors.ErrUnsupported
	}
	return l.get().ExecuteTemplate(w, name, data)
}

// Clone returns a fresh parse: html/template refuses to clone a template
// that has executed, and the shared one may have (at start-up nothing
// had).
func (l lazyTmpl) Clone() (*htmltemplate.Template, error) {
	if embeddedBuild {
		return nil, errors.ErrUnsupported
	}
	return l.parse(), nil
}
