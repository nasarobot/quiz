package auth

// User is a host account as the API shows it. The password hash is deliberately not a field
// here, so it can never be written into a response by accident.
type User struct {
	ID    string `json:"id"`
	Email string `json:"email"`
}
