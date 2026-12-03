package domain

// These are transport-independent DTOs exchanged by the panel application
// layer and its HTTP delivery adapter.
type AcceptedOperation struct {
	OperationID string `json:"operation_id"`
	Status string `json:"status"`
	Username string `json:"username,omitempty"`
}

type OperationSnapshot struct {
	OperationID string `json:"operation_id"`
	Status string `json:"status"`
	Username string `json:"username,omitempty"`
}

type UserClientBundle struct {
	NaiveLink string `json:"naive_link"`
	ShadowrocketLink string `json:"shadowrocket_link"`
	NaiveQR string `json:"naive_qr"`
	ShadowrocketQR string `json:"shadowrocket_qr"`
}

type Connection struct {
	ID string `json:"id"`
	Name string `json:"name"`
	Domain string `json:"domain"`
	Port int `json:"port"`
	Protocols []string `json:"protocols"`
}
