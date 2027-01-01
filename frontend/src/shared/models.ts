export type ClientOptions = {
  user_agent: string;
  keepalive: number;
  mtu: number;
  quic: boolean;
  bbr: boolean;
};
export type Status = {
  client?: ClientOptions;
  status: string;
  domain: string;
  http3: boolean;
  uot?: boolean;
  tfo?: boolean;
  listen_port: number;
  users_configured: boolean;
  user_count: number;
  service: string;
};

export type Conn = {
  id: string;
  name: string;
  domain: string;
  probe_domain: string;
  resolved_ips: string[];
  probe_resolved_ips: string[];
  port: number;
  protocols: string[];
};

export type Bundle = {
  naive_link: string;
  shadowrocket_link: string;
  naive_qr: string;
  shadowrocket_qr: string;
};

export type UserSubscription = { url: string };

export type CertificateSummary = {
  subject: string;
  issuer: string;
  serial_number: string;
  not_before: string;
  not_after: string;
  dns_names: string[];
  signature_algorithm: string;
  public_key_algorithm: string;
};
export type ConnectionTLSDetails = {
  status: string;
  domain: string;
  port: number;
  resolved_ips: string[];
  tls_valid: boolean;
  tls_version?: string;
  cipher_suite?: string;
  subject?: string;
  issuer?: string;
  serial_number?: string;
  dns_names: string[];
  ip_addresses: string[];
  email_addresses: string[];
  signature_algorithm?: string;
  public_key_algorithm?: string;
  certificate_version?: number;
  chain: CertificateSummary[];
  not_before?: string;
  not_after?: string;
  days_remaining: number;
  error?: string;
  checked_at: string;
};
export type ConnectionDiagnostics = {
  connection: ConnectionTLSDetails;
  probe: ConnectionTLSDetails;
};
export type AcceptedOperation = {
  operation_id: string;
  status: "accepted";
  username?: string;
};
export type ActiveDeviceDetails = {
  remote_ip: string;
  user_agent: string;
  client_app?: string;
  client_version?: string;
  os?: string;
  country_code?: string;
  country?: string;
  region?: string;
  city?: string;
  asn?: number;
  as_organization?: string;
  active?: boolean;
  first_seen: string;
  last_seen: string;
};
export type PanelUser = {
  constraints?:{Revision:string;Group:string;Comment:string;MaxIPs:number;UpMbps:number;DownMbps:number;Days:number;Cycle:string};
  activated?:number;
  policy_revision?: string;
  username: string;
  expires_at?: string;
  traffic_limit_bytes: number;
  used_bytes: number;
  uploaded_bytes?: number;
  downloaded_bytes?: number;
  last_remote_ip?: string;
  last_user_agent?: string;
  last_country_code?: string;
  last_country?: string;
  last_region?: string;
  last_city?: string;
  last_asn?: number;
  last_as_organization?: string;
  disabled: boolean;
  active_sessions: number;
  active_devices: number;
  active_device_details?: ActiveDeviceDetails[];
  last_seen?: string;
  online: boolean;
};
export type UserPolicy = {
  expires_at: string;
  traffic_limit_bytes: number;
  disabled: boolean;
};
export type UserMutation =
  | {
      action: "create";
      payload: {
        username: string;
        password: string;
        outbound?: string;
      } & UserPolicy;
    }
  | {
      action: "edit";
      payload: {
        policy_revision?: string;
        username: string;
        new_username?: string;
        password?: string;
        outbound?: string;
      } & UserPolicy;
    }
  | { action: "rotate"; payload: { username: string; password: string } }
  | { action: "delete"; payload: { username: string } }
  | {
      action: "update";
      payload: {
        username: string;
        policy_revision?: string;
      } & Partial<UserPolicy>;
    }
  | { action: "reset-traffic"; payload: { username: string } }
  | {
      action: "rename";
      payload: { username: string; new_username: string; password?: string };
    };
export type ConnectionUpdate = {
  listen_port: number;
  domain: string;
  http3: boolean;
  uot: boolean;
  tfo: boolean;
  client: ClientOptions;
};
export type AccountUpdate =
  | { kind: "username"; username: string; current_password: string }
  | { kind: "password"; current_password: string; new_password: string };

export type UsersResponse = { users: PanelUser[] };
export type ConnectionsResponse = { connections: Conn[] };
export type LoginResponse = { csrf_token: string; username: string };

export type SystemMetrics = {
  cpu_percent: number;
  memory_used: number;
  memory_total: number;
  swap_used: number;
  swap_total: number;
  disk_used: number;
  disk_total: number;
  rx_bytes_per_second: number;
  tx_bytes_per_second: number;
  tcp_connections: number;
  udp_connections: number;
  uptime_seconds: number;
  panel_memory: number;
  panel_goroutines: number;
  server_ip: string;
  sampled_at: string;
  history: SystemMetricSample[];
};
export type SystemMetricSample = {
  sampled_at: string;
  cpu_percent: number;
  rx_bytes_per_second: number;
  tx_bytes_per_second: number;
  tcp_connections: number;
  udp_connections: number;
  memory_percent: number;
  swap_percent: number;
  disk_percent: number;
};
