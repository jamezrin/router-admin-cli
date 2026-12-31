package router

// SystemSettings are the settings of the admin panel itself.
type SystemSettings struct {
	// SessionTimeout is how long a session may be idle before the router ends it.
	SessionTimeout Duration `json:"session_timeout"`
}
