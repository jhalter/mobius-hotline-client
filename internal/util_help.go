package internal

import "charm.land/bubbles/v2/key"

// Bindings shared by screens whose help line can expand with "?". They are
// only used on screens without a text input, where "?" is free.
var (
	moreHelpBinding = key.NewBinding(key.WithKeys("?"), key.WithHelp("?", "more"))
	lessHelpBinding = key.NewBinding(key.WithKeys("?"), key.WithHelp("?", "less"))
)
