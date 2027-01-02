export type NavigationItem={key:string;label:string;children?:NavigationItem[]};

export const systemTools=[
 {key:"telegram",label:"Telegram"},
 {key:"route",label:"Проверка маршрута"},
 {key:"fleet",label:"Серверы"},
 {key:"traffic",label:"Трафик"},
 {key:"statistics",label:"Статистика"},
] as const;

export const navigation:NavigationItem[]=[
 {key:"overview",label:"Обзор"},
 {key:"users",label:"Пользователи"},
 {key:"domain-group",label:"Домены и Self-SNI",children:[{key:"connections",label:"Подключения"},{key:"decoys",label:"Decoy-сайты"},{key:"acl",label:"ACL"}]},
 {key:"routing",label:"Маршрутизация"},
 {key:"system-group",label:"Система",children:[
  {key:"security",label:"Безопасность"},
  ...systemTools,
  {key:"updates",label:"Обновления"},
  {key:"diagnostics",label:"Диагностика"},
  {key:"audit",label:"Журнал событий"},
  {key:"backups",label:"Резервные копии"},
  {key:"notifications",label:"Уведомления"},
  {key:"settings",label:"Настройки"}
 ]}
];

export function navigationPage(key:string):{key:string;label:string;parent?:string}{
 if(key==="control")key="telegram"; // Old bookmarks opened the first tab, Telegram.
 for(const item of navigation){
  if(item.children){const child=item.children.find(c=>c.key===key);if(child)return {key:child.key,label:child.label,parent:item.key};}
  else if(item.key===key)return {key:item.key,label:item.label};
 }
 return {key:"overview",label:"Обзор"};
}

export function expandActiveParent(keys:string[],active:string):string[]{
 const parent=navigationPage(active).parent;
 return parent&&!keys.includes(parent)?[...keys,parent]:keys;
}

export function initialOpenKeys(active:string):string[]{
 return expandActiveParent([],active);
}
