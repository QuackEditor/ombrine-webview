package engine

// WebGLGPUStatus reports live and GPU contexts in this document. Call only
// inside Page.Do, on the document's event loop.
func (d *Doc) WebGLGPUStatus() (int, int) {
	if d.ds == nil {
		return 0, 0
	}
	if w, ok := d.ds.win.(interface{ WebGLGPUStatus() (int, int) }); ok {
		return w.WebGLGPUStatus()
	}
	return 0, 0
}
