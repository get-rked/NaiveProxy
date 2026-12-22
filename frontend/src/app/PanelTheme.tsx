import React,{createContext,useContext,useEffect,useLayoutEffect,useState} from "react";
import {ConfigProvider,theme} from "antd";
import {parseThemeMode,resolveTheme,nextThemeMode,THEME_STORAGE_KEY,type ThemeMode} from "./themeMode";
const ThemeContext=createContext<{mode:ThemeMode;resolvedTheme:"light"|"dark";setMode:(mode:ThemeMode)=>void}>({mode:"light",resolvedTheme:"light",setMode:()=>{}});
export function useResolvedTheme(){return useContext(ThemeContext).resolvedTheme;}
function readMode():ThemeMode {try{return parseThemeMode(localStorage.getItem(THEME_STORAGE_KEY))}catch{return "light"}}
function systemDark(){return typeof window.matchMedia==="function"&&window.matchMedia("(prefers-color-scheme: dark)").matches}
export function PanelTheme({children,nonce}:{children:React.ReactNode;nonce:string}){
 const [mode,setMode]=useState<ThemeMode>(readMode);
 const [prefersDark,setPrefersDark]=useState(systemDark);
 const resolvedTheme=resolveTheme(mode,prefersDark);
 const dark=resolvedTheme==="dark";
 useEffect(()=>{
  if(typeof window.matchMedia!=="function")return;
  const query=window.matchMedia("(prefers-color-scheme: dark)");
  const sync=()=>setPrefersDark(query.matches);sync();
  if(typeof query.addEventListener==="function"){query.addEventListener("change",sync);return()=>query.removeEventListener("change",sync)}
  query.addListener(sync);return()=>query.removeListener(sync);
 },[]);
 useEffect(()=>{try{localStorage.setItem(THEME_STORAGE_KEY,mode)}catch{}},[mode]);
 useLayoutEffect(()=>{document.documentElement.dataset.theme=dark?"dark":"light";document.querySelector('meta[name="color-scheme"]')?.setAttribute("content",dark?"dark":"light")},[dark]);
 return <ThemeContext.Provider value={{mode,resolvedTheme,setMode}}><ConfigProvider csp={{nonce}} theme={{
  algorithm:dark?theme.darkAlgorithm:theme.defaultAlgorithm,
  token:{colorPrimary:dark?"#9aafff":"#425bd2",colorInfo:dark?"#9aafff":"#425bd2",colorSuccess:dark?"#78dbad":"#16865a",colorBgLayout:dark?"#14171c":"#f6f7f9",colorBgContainer:dark?"#1e232b":"#ffffff",colorBgElevated:dark?"#252b35":"#ffffff",colorText:dark?"#edf1f7":"#202c3b",colorTextSecondary:dark?"#a5afbe":"#657286",colorBorder:dark?"#333b47":"#dfe4ea",colorBorderSecondary:dark?"#333b47":"#e6eaf0",borderRadius:10,fontFamily:'Inter, -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif',controlHeight:36},
  components:{Menu:{darkItemBg:dark?"#191d24":"#19273b",darkSubMenuItemBg:dark?"#191d24":"#19273b",darkItemColor:dark?"#b1bac8":"#b7c4d5",darkItemSelectedBg:dark?"#2b354d":"#334766",darkItemSelectedColor:"#ffffff",darkItemHoverBg:dark?"#252c36":"#293a53"},Button:{primaryColor:dark?"#151c30":"#ffffff",fontWeight:600,primaryShadow:"none",defaultShadow:"none"},Table:{cellPaddingBlock:14,cellPaddingInline:16,headerBorderRadius:10,headerBg:dark?"#252b35":"#f6f7f9",rowHoverBg:dark?"#252c36":"#f2f4fb"},Form:{itemMarginBottom:20,labelFontSize:13},Modal:{titleFontSize:18},Card:{headerFontSize:16}}
 }}>{children}</ConfigProvider></ThemeContext.Provider>
}
const themeLabels:Record<ThemeMode,string>={light:"Светлая",system:"Системная",dark:"Тёмная"};
const nextThemeLabels:Record<ThemeMode,string>={light:"светлую",system:"системную",dark:"тёмную"};
export function ThemeControl(){
 const {mode,setMode}=useContext(ThemeContext);
 const next=nextThemeMode(mode);
 const label="Тема: "+themeLabels[mode]+". Переключить на "+nextThemeLabels[next];
 return <button type="button" className="theme-control" data-mode={mode} title={label} aria-label={label} onClick={()=>setMode(next)}>
  <svg className="theme-glyph" viewBox="0 0 32 32" width="22" height="22" fill="none" stroke="currentColor" strokeWidth="2.5" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" focusable="false">
   <g className="theme-symbol theme-sun">
    <circle cx="16" cy="16" r="6"/>
    {Array.from({length:8},(_,i)=><path key={i} d="M16 3.5v3" transform={`rotate(${i*45} 16 16)`}/>)}
   </g>
   <g className="theme-symbol theme-system">
    <path d="M13.5 9.5a7 7 0 0 0 0 13M16 3.5v3M7.2 7.2l2.2 2.2M3.5 16h3M7.2 24.8l2.2-2.2M16 25.5v3M19 6a10.5 10.5 0 0 1 0 20"/>
   </g>
   <g className="theme-symbol theme-moon">
    <path d="M18 5.2A11 11 0 1 0 26.8 19 9 9 0 0 1 18 5.2Z"/>
   </g>
  </svg>
 </button>
}
