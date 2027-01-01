package host

func (t *Tab) procGone() bool {
	select {
	case <-t.proc.Done():
		return true
	default:
		return false
	}
}

// frameBytes is the shared frame memory mapped by both the browser and
// the tab. The budget charges it to neither side twice.
func (t *Tab) frameBytes() int64 {
	if t.proc == nil {
		return 0
	}
	return int64(len(t.proc.Shm))
}
