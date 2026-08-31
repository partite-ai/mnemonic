package consolidate

// An opening is where a call of the pass that opens observations makes its
// actions: the observations the pass has opened, and the keys that name them.
type draftKeys struct {
	drafts *draftObservationSet

	// read names the observations the call was shown, and made names the ones
	// the same answer opened. A later action of that answer amends one by the
	// key it was opened under.
	read map[string]int
	made map[string]int
}

// number returns which observation of the set a key names.
func (c *draftKeys) number(key string) (int, bool) {
	if n, ok := c.made[key]; ok {
		return n, true
	}
	n, ok := c.read[key]
	return n, ok
}

// at returns the observation a key names.
func (c *draftKeys) at(key string) (*draftObservation, bool) {
	n, ok := c.number(key)
	if !ok {
		return nil, false
	}
	held, ok := c.drafts.held[n]
	return held, ok
}
