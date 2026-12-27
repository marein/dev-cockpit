package assistant

import "slices"

// reordered returns a list the user sorts by hand in the order of ids. The
// entries ids names swap places among themselves. Every other entry keeps its
// place, so one made during the drag does not move. An id that is not in the
// list is ignored, a repeated one counts once. It returns false when ids names
// no entry of the list.
func reordered[T any](list []T, id func(T) string, ids []string) ([]T, bool) {
	at := make(map[string]int, len(list))
	for i, entry := range list {
		at[id(entry)] = i
	}
	var slots []int
	var moved []T
	for _, want := range ids {
		i, ok := at[want]
		if !ok {
			continue
		}
		delete(at, want)
		slots = append(slots, i)
		moved = append(moved, list[i])
	}
	slices.Sort(slots)
	out := slices.Clone(list)
	for i, slot := range slots {
		out[slot] = moved[i]
	}
	return out, len(slots) > 0
}
