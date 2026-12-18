export function saveJson(name:string,text:string){
 const url=URL.createObjectURL(new Blob([text],{type:"application/json"}));
 const a=document.createElement("a");
 a.href=url;
 a.download=name;
 document.body.appendChild(a);
 a.click();
 a.remove();
 window.setTimeout(()=>URL.revokeObjectURL(url),1000);
}
