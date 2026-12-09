package player

import "math/rand/v2"

// shuffleOrder shuffles the current play order, with the chosen track first.
func (p *Player) shuffleOrder(first int) {
	// For a short queue, Go can finish the shuffle in the time a native call takes.
	if len(p.order) < 128 || !nativeShuffle(p.order, first) {
		shuffleOrderGo(p.order, first)
	}
}

func shuffleOrderGo(order []int, first int) {
	rand.Shuffle(len(order), func(i, j int) { order[i], order[j] = order[j], order[i] })
	for i, entry := range order {
		if entry == first {
			order[0], order[i] = order[i], order[0]
			break
		}
	}
}
