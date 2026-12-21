package vm

// mergeSortIndex stably sorts indices by the elements they name, comparing right before left as mergeSort does.
func (m *Machine) mergeSortIndex(order *obj, items []*obj, idx, tmp []int) {
	n := len(idx)
	if n <= 1 {
		return
	}
	mid := n / 2
	m.mergeSortIndex(order, items, idx[:mid], tmp)
	m.mergeSortIndex(order, items, idx[mid:], tmp)
	l, r, o := 0, mid, 0
	for l < mid && r < n {
		verdict := m.callValueLent(order, []*obj{items[idx[r]], items[idx[l]]})
		less := m.r.Entity(m.deref(verdict).ent).Name == "Less"
		m.release(verdict)
		if less {
			tmp[o] = idx[r]
			r++
		} else {
			tmp[o] = idx[l]
			l++
		}
		o++
	}
	o += copy(tmp[o:], idx[l:mid])
	copy(tmp[o:], idx[r:n])
	copy(idx, tmp[:n])
}

// trySortByItems sorts arr's indices stably before permuting the slots, so a panic or refused
// allocation during comparison leaves every element in its original order and drops none.
func (m *Machine) trySortByItems(key string, arr, order *obj) *obj {
	n := len(arr.fields)
	if n > 1 {
		if m.faultTick() {
			return m.allocError()
		}
		idx := make([]int, n)
		tmp := make([]int, n)
		for i := range idx {
			idx[i] = i
		}
		m.mergeSortIndex(order, arr.fields, idx, tmp)
		if m.wrapRefused(1) {
			return m.allocError()
		}
		for i, old := range idx {
			tmp[old] = i
		}
		for i := range n {
			for tmp[i] != i {
				j := tmp[i]
				arr.fields[i], arr.fields[j] = arr.fields[j], arr.fields[i]
				tmp[i], tmp[j] = tmp[j], tmp[i]
			}
		}
		return m.ok(unitObj)
	}
	if m.wrapRefused(1) {
		return m.allocError()
	}
	return m.ok(unitObj)
}
