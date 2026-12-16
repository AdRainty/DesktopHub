import {createRoot} from 'react-dom/client'
import {useState,useEffect} from 'react'
import {LayoutDashboard,Settings2,Activity,PanelsTopLeft,Monitor,Clock3,ChevronRight,X,CheckCircle2} from 'lucide-react'
import {api,host,type State,type Props,useTimeString} from './api'
import './style.css'
import {SchedulePage,PowerPage,Next} from './Power'
import {Index} from './Index'
import {Database} from 'lucide-react'
import {Shortcuts,Recents} from './Quick'
import {Timer,ShieldCheck,Command} from 'lucide-react'

const pages = {
 home:['概览',LayoutDashboard,Home],
 schedule:['定时关机',Timer,SchedulePage],
 power:['会话保活',ShieldCheck,PowerPage],
 shortcuts:['快捷启动',Command,Shortcuts],
 index:['文件搜索',Database,Index],
 settings:['通用设置',Settings2,Settings],
 logs:['日志与诊断',Activity,Logs]
} as const
function Clock(){
 const [now,set]=useState(new Date())
 useEffect(()=>{const i=setInterval(()=>set(new Date()),1000);return ()=>clearInterval(i)},[])
 return <div><div className="clock">{useTimeString(now)}</div><div>{now.toLocaleDateString('zh-CN',{year:'numeric',month:'long',day:'numeric',weekday:'long'})}</div></div>
}
function Home({s,go,run}:Props){return <>
 <section className="hero row between"><Clock/><Next s={s}/></section>
 <div className="grid2">
 <section><h3><Monitor/> 后端工作集</h3><strong>{s.memory?(s.memory/1048576).toFixed(1)+' MB':'读取失败'}</strong><p>仅主进程，不含 WebView2</p></section>
 <section><h3><ShieldCheck/> 会话保活</h3><strong>{s.power}</strong><button className="link" onClick={()=>go('power')}>管理策略 <ChevronRight/></button></section>
 </div><section className="row between"><div><h3><Database/> {s.files.active} · {s.files.status.State}</h3><p>本机索引 {s.files.status.Count.toLocaleString()} 条 · 应用入口 {s.quick.apps} 个</p></div><button onClick={()=>go('index')}>管理索引 <ChevronRight/></button></section><Recents {...{s,go,run}}/></>}
function Settings({s,run}:Props){return <>
 <section><h3>外观</h3><div className="row">{[['system','跟随系统'],['light','浅色'],['dark','深色']].map(([id,label])=><button key={id} className={id===s.cfg.Theme?'primary':''} onClick={()=>run(api.Theme(id))}>{label}</button>)}</div></section>
 <section><h3>数据目录 · {s.dry?'模拟环境':s.portable?'便携模式':'标准模式'}</h3><code>{s.root}</code></section>
 </>}
function Logs({s,run}:Props){
 const [data,set]=useState<{Stamp:string;Event:string;Detail:string}[]>([])
 function refresh(){run(api.History().then(set))}
 useEffect(refresh,[])
 return <section><div className="row between"><h3>最近 100 条活动</h3><button onClick={refresh}>刷新</button></div><p>{s.root}\\hub.log</p>{data.map((a,i)=><div className="entry" key={i}><small>{a.Stamp}</small><b>{a.Event}</b><span>{a.Detail}</span></div>)}</section>
}
function App(){
 const [s,set]=useState<State>(),[page,nav]=useState<keyof typeof pages>('home'),[toast,tell]=useState('')
 const go=(id:string)=>{if(Object.hasOwn(pages,id))nav(id as keyof typeof pages)}
 const fail=(e:unknown)=>tell('操作失败 · '+String(e))
 const refresh=()=>api.State().then(set).catch(fail)
 const run=(p:Promise<unknown>,message='')=>{p.then(()=>{if(message)tell(message);refresh()}).catch(fail)}
 useEffect(()=>{api.Ready();refresh();host.EventsOn('page',go);host.EventsOn('refresh',refresh)
 const timer=setInterval(()=>{if(!document.hidden)refresh()},15000);return ()=>clearInterval(timer)},[])
 useEffect(()=>{if(toast){const i=setTimeout(()=>tell(''),5200);return ()=>clearTimeout(i)}},[toast])
 if(!s)return <p>{toast||'正在打开 Desktop Hub…'}</p>
 const [title,,View]=pages[page]
 return <div className="app" data-theme={s.cfg.Theme}>
 <aside><div className="brand"><span><PanelsTopLeft/></span>Desktop Hub</div>
 {Object.entries(pages).map(([id,[label,Icon]])=><button key={id} className={id===page?'active':''} onClick={()=>go(id)}><Icon/>{label}</button>)}
 <footer><CheckCircle2/>{s.dry?'模拟运行':s.portable?'便携模式':'本地运行'}</footer></aside>
 <main key={page}><header><h1>{title}</h1>{page==='home'&&<button onClick={()=>go('schedule')}><Timer/>管理关机计划</button>}</header>
 {s.quick.hotErr&&<div className="warning">{s.quick.hotErr}，请在快捷启动中更换组合键。</div>}
 {s.warning&&<div className="warning">{s.warning}</div>}
 <View {...{s,go,run}}/></main>
 {toast&&<button className="toast" onClick={()=>tell('')}>{toast}<X/></button>}
 </div>
}
createRoot(document.getElementById('root')!).render(<App/>)
