export type SubscriptionFormat="sing-box"|"naive"|"shadowrocket"|"uri";
type ClientLinks={naive_link:string;shadowrocket_link:string};

// sing-box QR scanners accept one remote-profile import URI, not a list
// of connection links or a raw JSON configuration.
export function singBoxProfileLinks(subscriptionURL:string,username:string){
 if(!subscriptionURL)return {profileURL:"",importURL:""};
 const url=new URL(subscriptionURL);
 if(!["https:","http:"].includes(url.protocol)||url.username||url.password)throw new Error("Недопустимый URL подписки");
 url.hash="";
 url.searchParams.set("format","sing-box");
 const profileURL=url.href;
 const importURL="sing-box://import-remote-profile?url="+encodeURIComponent(profileURL)+"#"+encodeURIComponent("NaiveProxy - "+username);
 return {profileURL,importURL};
}
export function subscriptionPayload(format:SubscriptionFormat,subscriptionURL:string,username:string,bundle?:ClientLinks):string {
 switch(format){
  case "sing-box":return singBoxProfileLinks(subscriptionURL,username).importURL;
  case "naive":return bundle?.naive_link||"";
  case "shadowrocket":return bundle?.shadowrocket_link||"";
  case "uri":return subscriptionURL;
 }
}

 // The outer HTTPS link is a subscription endpoint; sing-box's QR parser
 // reads its nested url query parameter as the remote JSON profile.
 export function commonSubscriptionLink(subscriptionURL:string,username:string):string {
  if(!subscriptionURL)return "";
  const {profileURL}=singBoxProfileLinks(subscriptionURL,username);
  const url=new URL(subscriptionURL);
  url.searchParams.set("format","auto");
  url.searchParams.set("url",profileURL);
  url.hash=encodeURIComponent("NaiveProxy - "+username);
  return url.href;
 }
