package users

type User struct {
 ID string `json:"id"`
 Username string `json:"username"`
 Status string `json:"status"`
 CreatedAt string `json:"created_at"`
 UpdatedAt string `json:"updated_at"`
}
