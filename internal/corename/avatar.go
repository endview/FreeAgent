package corename

// Avatar IDs name bundled assets. An empty value restores the default.
func ValidAvatar(id string) bool {
	switch id {
	case "", "claude", "gpt", "deepseek", "gemini", "grok", "qwen", "glm", "kimi", "minimax", "doubao":
		return true
	}
	return false
}
