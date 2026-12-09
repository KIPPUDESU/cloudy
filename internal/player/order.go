package player

// fullOrder reports whether the saved or shared play order contains every catalog index once.
func fullOrder(order []int, catalog int) bool {
	if len(order) != catalog {
		return false
	}
	// On short orders the native call costs more than the Go scan. The Rust
	// bitmap uses one bit per track when restoring a large library.
	if len(order) >= 8192 {
		if valid, handled := nativeFullOrder(order); handled {
			return valid
		}
	}
	return fullOrderGo(order)
}

func fullOrderGo(order []int) bool {
	seen := make([]bool, len(order))
	for _, i := range order {
		if i < 0 || i >= len(order) || seen[i] {
			return false
		}
		seen[i] = true
	}
	return true
}
