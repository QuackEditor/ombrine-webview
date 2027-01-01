package host

func (t *Tab) procGone() bool {
	select {
	case <-t.proc.Done():
		return true
	default:
		return false
	}
}
