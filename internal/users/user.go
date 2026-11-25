package users
type User struct{
 ID string `json:"id"`
 Username string `json:"username"`
 Status string `json:"status"`
 ExpiresAt string `json:"expires_at,omitempty"`
 TrafficLimitBytes int64 `json:"traffic_limit_bytes"`
 TrafficUsedBytes int64 `json:"traffic_used_bytes"`
 CreatedAt string `json:"created_at"`
 UpdatedAt string `json:"updated_at"`
}
type Credential struct{ID string;Username string;Password string;TrafficLimitBytes int64;TrafficUsedBytes int64}
