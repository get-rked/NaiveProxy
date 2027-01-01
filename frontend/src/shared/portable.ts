export interface PortableAccount {
  username:string;
  password:string;
  expires_at:string;
  traffic_limit_bytes:number;
  disabled:boolean;
  outbound:string;
}

const encoder=new TextEncoder();
const header=encoder.encode("NP-ACCOUNTS-1");
const prefix=header.length+16+12;
async function keyFor(phrase:string,salt:Uint8Array<ArrayBuffer>){
  if(phrase.length<16||phrase.length>512)throw Error("Для архива нужна фраза длиной от 16 до 512 символов");
  const source=await crypto.subtle.importKey("raw",encoder.encode(phrase),"PBKDF2",false,["deriveKey"]);
  return crypto.subtle.deriveKey({name:"PBKDF2",hash:"SHA-256",iterations:600000,salt},source,
    {name:"AES-GCM",length:256},false,["encrypt","decrypt"]);
}
function validate(rows:PortableAccount[]){
  if(!Array.isArray(rows)||!rows.length||rows.length>500)throw Error("Ожидалось от 1 до 500 записей");
  const seen=new Set<string>();
  for(const row of rows){
    if(!row||typeof row.username!=="string"||!/^[a-zA-Z0-9._-]{1,64}$/.test(row.username)||
       seen.has(row.username)||typeof row.password!=="string"||!/^[A-Za-z0-9._~!$()*+,=@%/-]{12,128}$/.test(row.password)||
       typeof row.expires_at!=="string"||row.expires_at.length>64||row.expires_at&&!Number.isFinite(Date.parse(row.expires_at))||
       !Number.isSafeInteger(row.traffic_limit_bytes)||row.traffic_limit_bytes<0||
       typeof row.disabled!=="boolean"||typeof row.outbound!=="string"||row.outbound.length>64)throw Error("Некорректная запись или повтор имени");
    seen.add(row.username);
  }
  return rows;
}
export async function pack(rows:PortableAccount[],phrase:string){
  const payload=encoder.encode(JSON.stringify(validate(rows)));
  const salt=crypto.getRandomValues(new Uint8Array(16));
  const iv=crypto.getRandomValues(new Uint8Array(12));
  const key=await keyFor(phrase,salt);
  const bytes=await crypto.subtle.encrypt({name:"AES-GCM",iv,additionalData:header},key,payload);
  const file=new Uint8Array(prefix+bytes.byteLength);
  file.set(header);file.set(salt,header.length);file.set(iv,header.length+16);file.set(new Uint8Array(bytes),prefix);
  return file;
}
export async function unpack(file:ArrayBuffer,phrase:string):Promise<PortableAccount[]>{
  const bytes=new Uint8Array(file);
  if(bytes.length<prefix+16||bytes.length>1048576||!header.every((n,i)=>n===bytes[i]))throw Error("Неверный формат");
  const iv=bytes.slice(header.length+16,prefix);
  const key=await keyFor(phrase,bytes.slice(header.length,header.length+16));
  const data=await crypto.subtle.decrypt({name:"AES-GCM",iv,additionalData:header},key,bytes.slice(prefix));
  return validate(JSON.parse(new TextDecoder().decode(data)));
}
