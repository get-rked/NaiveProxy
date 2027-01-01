package accounts

import "strings"

type Constraints struct{
 Revision string
 MaxIPs,UpMbps,DownMbps,Days int
 Group,Comment,Cycle string
}

func (p Constraints) Valid()bool{
 if p.MaxIPs<0||p.MaxIPs>500||p.UpMbps<0||p.UpMbps>100000||p.DownMbps<0||p.DownMbps>100000||p.Days<0||p.Days>3650{return false}
 if len(p.Group)>96||len(p.Comment)>512||len(p.Revision)>64||strings.ContainsAny(p.Group+p.Comment,"\x00\r\n"){return false}
 switch p.Cycle{case "","off","daily","weekly","monthly":return true}
 return false
}
