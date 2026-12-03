package tlsmanager

import("database/sql";"encoding/json";"errors";"fmt";"time")
var ErrNoAssignedCertificate=errors.New("для домена не назначен сертификат")
func(s *Service)AssignToDomain(domainID,certificateID string)error{
 var hostname,probe string
 if e:=s.db.QueryRow("SELECT hostname,probe_domain FROM domain_profiles WHERE id=?",domainID).Scan(&hostname,&probe);e==sql.ErrNoRows{return fmt.Errorf("профиль домена не найден")}else if e!=nil{return e}
 var raw string
 if e:=s.db.QueryRow("SELECT domains_json FROM tls_certificates WHERE id=?",certificateID).Scan(&raw);e==sql.ErrNoRows{return fmt.Errorf("сертификат не найден")}else if e!=nil{return e}
 var domains []string;if e:=json.Unmarshal([]byte(raw),&domains);e!=nil{return fmt.Errorf("прочитать SAN сертификата: %w",e)}
 covered:=map[string]bool{};for _,d:=range domains{covered[d]=true}
 if !covered[hostname]||!covered[probe]{return fmt.Errorf("сертификат должен покрывать домен подключения %s и probe-домен %s",hostname,probe)}
 _,e:=s.db.Exec("INSERT INTO domain_tls_assignments(domain_id,certificate_id,assigned_at) VALUES(?,?,?) ON CONFLICT(domain_id) DO UPDATE SET certificate_id=excluded.certificate_id,assigned_at=excluded.assigned_at",domainID,certificateID,time.Now().UTC().Format(time.RFC3339Nano));return e
}
func(s *Service)PathsForDomain(domainID string)(string,string,error){
 var cert,key string;e:=s.db.QueryRow("SELECT c.cert_path,c.key_path FROM tls_certificates c JOIN domain_tls_assignments a ON a.certificate_id=c.id WHERE a.domain_id=?",domainID).Scan(&cert,&key)
 if e==sql.ErrNoRows{return "","",ErrNoAssignedCertificate};return cert,key,e
}
func(s *Service)ForDomain(domainID string)(Certificate,error){
 c,ok,e:=s.OptionalForDomain(domainID);if e!=nil{return Certificate{},e};if !ok{return Certificate{},ErrNoAssignedCertificate};return c,nil
}
func(s *Service)OptionalForDomain(domainID string)(Certificate,bool,error){
 var c Certificate;var raw string;e:=s.db.QueryRow("SELECT c.id,c.name,c.domains_json,c.not_before,c.not_after,c.fingerprint_sha256,c.created_at,c.cert_path,c.key_path FROM tls_certificates c JOIN domain_tls_assignments a ON a.certificate_id=c.id WHERE a.domain_id=?",domainID).Scan(&c.ID,&c.Name,&raw,&c.NotBefore,&c.NotAfter,&c.Fingerprint,&c.CreatedAt,&c.certPath,&c.keyPath)
 if e==sql.ErrNoRows{return Certificate{},false,nil};if e!=nil{return Certificate{},false,e};if e:=json.Unmarshal([]byte(raw),&c.Domains);e!=nil{return Certificate{},false,e};return c,true,nil
}
func(s *Service)UnassignDomain(domainID string)error{res,e:=s.db.Exec("DELETE FROM domain_tls_assignments WHERE domain_id=?",domainID);if e!=nil{return e};n,e:=res.RowsAffected();if e!=nil{return e};if n==0{return fmt.Errorf("назначение сертификата не найдено")};return nil}
