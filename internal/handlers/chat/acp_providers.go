package chat

// The agy executor can use a referenced Antigravity account or imported tokens.
func isACPProvider(provider string) bool {
	return provider == "agy-acp"
}
