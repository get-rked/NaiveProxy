package main

import "naiveproxy-panel/internal/clientconfig"

type settings struct {
	Server struct {
		Domain     string                `json:"domain"`
		HTTP3      bool                  `json:"http3"`
		UOT        bool                  `json:"uot"`
		TFO        *bool                 `json:"tfo"`
		Client     *clientconfig.Options `json:"client,omitempty"`
		ListenPort int                   `json:"listen_port"`
	} `json:"server"`
	Privacy struct {
		ProbeSecret string `json:"probe_secret"`
	} `json:"privacy"`
	Egress struct {
		Upstream string `json:"upstream"`
	} `json:"egress"`
	UsersConfigured bool     `json:"users_configured"`
	UserCount       int      `json:"user_count"`
	Usernames       []string `json:"usernames"`
}

type statusResponse struct {
	Status          string                `json:"status"`
	Domain          string                `json:"domain,omitempty"`
	HTTP3           bool                  `json:"http3"`
	UOT             bool                  `json:"uot"`
	TFO             *bool                 `json:"tfo"`
	Client          *clientconfig.Options `json:"client,omitempty"`
	ListenPort      int                   `json:"listen_port,omitempty"`
	UsersConfigured bool                  `json:"users_configured"`
	UserCount       int                   `json:"user_count"`
	Service         string                `json:"service"`
}

type panelConnection struct {
	ResolvedIPs      []string `json:"resolved_ips"`
	ProbeResolvedIPs []string `json:"probe_resolved_ips"`
	ID               string   `json:"id"`
	Name             string   `json:"name"`
	Domain           string   `json:"domain"`
	ProbeDomain      string   `json:"probe_domain"`
	Port             int      `json:"port"`
	Protocols        []string `json:"protocols"`
}
