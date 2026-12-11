import React,{createContext,useContext,useEffect,useLayoutEffect,useState} from "react";
import {ConfigProvider,theme} from "antd";
import {parseThemeMode,resolveTheme,THEME_STORAGE_KEY,type ThemeMode} from "./themeMode";
const ThemeContext=createContext<{mode:ThemeMode;setMode:(mode:ThemeMode)=>void}>({mode:"light",setMode:()=>{}});
function readMode():ThemeMode {try{return parseThemeMode(localStorage.getItem(THEME_STORAGE_KEY))}catch{return "light"}}
function systemDark(){return typeof window.matchMedia==="function"&&window.matchMedia("(prefers-color-scheme: dark)").matches}
export function PanelTheme({children,nonce}:{children:React.ReactNode;nonce:string}){
 const [mode,setMode]=useState<ThemeMode>(readMode);
 const [prefersDark,setPrefersDark]=useState(systemDark);
 const dark=resolveTheme(mode,prefersDark)==="dark";
 useEffect(()=>{
  if(typeof window.matchMedia!=="function")return;
  const query=window.matchMedia("(prefers-color-scheme: dark)");
  const sync=()=>setPrefersDark(query.matches);sync();
  if(typeof query.addEventListener==="function"){query.addEventListener("change",sync);return()=>query.removeEventListener("change",sync)}
  query.addListener(sync);return()=>query.removeListener(sync);
 },[]);
 useEffect(()=>{try{localStorage.setItem(THEME_STORAGE_KEY,mode)}catch{}},[mode]);
 useLayoutEffect(()=>{document.documentElement.dataset.theme=dark?"dark":"light";document.querySelector('meta[name="color-scheme"]')?.setAttribute("content",dark?"dark":"light")},[dark]);
 return <ThemeContext.Provider value={{mode,setMode}}><ConfigProvider csp={{nonce}} theme={{
  algorithm:dark?theme.darkAlgorithm:theme.defaultAlgorithm,
  token:{colorPrimary:dark?"#9aafff":"#425bd2",colorInfo:dark?"#9aafff":"#425bd2",colorSuccess:dark?"#78dbad":"#16865a",colorBgLayout:dark?"#14171c":"#f6f7f9",colorBgContainer:dark?"#1e232b":"#ffffff",colorBgElevated:dark?"#252b35":"#ffffff",colorText:dark?"#edf1f7":"#202c3b",colorTextSecondary:dark?"#a5afbe":"#657286",colorBorder:dark?"#333b47":"#dfe4ea",colorBorderSecondary:dark?"#333b47":"#e6eaf0",borderRadius:7,fontFamily:'Inter, -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif',controlHeight:36},
  components:{Menu:{darkItemBg:dark?"#191d24":"#19273b",darkSubMenuItemBg:dark?"#191d24":"#19273b",darkItemColor:dark?"#b1bac8":"#b7c4d5",darkItemSelectedBg:dark?"#2b354d":"#334766",darkItemSelectedColor:"#ffffff",darkItemHoverBg:dark?"#252c36":"#293a53"},Button:{primaryColor:dark?"#151c30":"#ffffff"}}
 }}>{children}</ConfigProvider></ThemeContext.Provider>
}
export function ThemeControl(){
 const {mode,setMode}=useContext(ThemeContext);
 return <label className="theme-control"><span aria-hidden="true">{mode==="light"?"☀":mode==="dark"?"☾":"◐"}</span><select aria-label="Тема оформления" value={mode} onChange={event=>setMode(parseThemeMode(event.target.value))}><option value="light">Светлая</option><option value="dark">Тёмная</option><option value="system">Системная</option></select></label>
}
