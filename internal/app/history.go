package app

// History is owned by the UI thread. Snapshots use a shared immutable
// source, and must all be rebound after a verified device reconnect.
type History[T any] struct{ Past, Future []T }

func (h *History[T]) Clear() { *h = History[T]{} }
func (h *History[T]) Push(x T) {
	const limit = 12
	if len(h.Past) >= limit {
		h.Past = append([]T(nil), h.Past[len(h.Past)-limit+1:]...)
	}
	h.Past = append(h.Past, x)
	h.Future = nil
}
func (h *History[T]) Move(redo bool, current T) (T, bool) {
	from, to := &h.Past, &h.Future
	if redo {
		from, to = to, from
	}
	i := len(*from) - 1
	if i < 0 {
		return current, false
	}
	saved := (*from)[i]
	var zero T
	(*from)[i] = zero
	*from = (*from)[:i]
	*to = append(*to, current)
	return saved, true
}
func (h *History[T]) Each(fn func(T)) {
	for _, set := range [][]T{h.Past, h.Future} {
		for _, s := range set {
			fn(s)
		}
	}
}
