package router

// Traffic counts bytes through an interface, from the router's point of view.
type Traffic struct {
	Interface     string `json:"interface"`
	SentBytes     uint64 `json:"sent_bytes"`
	ReceivedBytes uint64 `json:"received_bytes"`
}
