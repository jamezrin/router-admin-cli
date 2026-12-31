package router

// PasswordChange replaces the password of the admin panel, whose current one
// opened the session. The action that takes it verifies the new one by logging
// in once.
type PasswordChange struct {
	New Secret `json:"new"`
}
