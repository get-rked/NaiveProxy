export type Status = {
  status: string;
  domain: string;
  http3: boolean;
  listen_port: number;
  users_configured: boolean;
  user_count: number;
  service: string;
};

export type Conn = {
  id: string;
  name: string;
  domain: string;
  port: number;
  protocols: string[];
};

export type Bundle = {
  naive_link: string;
  shadowrocket_link: string;
  naive_qr: string;
  shadowrocket_qr: string;
};
