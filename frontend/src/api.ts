export const api = (window as any).go.app.API
export const host = (window as any).runtime
export type Schedule = {Enabled:boolean;CatchUp:boolean;Daily:string;Weekly:string[];Reminders:number[]}
export type Power = {Enabled:boolean;Mode:string;Interval:number}
export type Item={ID:string;Name:string;Target:string;Kind:string;Source:string;Alias:string;Keywords:string;Icon:string;Dir:string;Args:string;Pinned:boolean;Last?:number}
export type State = {quick:{recent:Item[];apps:number;scanning:boolean;hotErr:string};cfg:{Theme:string;Hotkey:string;Schedule:Schedule;Power:Power};plan:{Authorized:boolean;Pending:boolean;Next:string;Source:string;Dates:Record<string,string>;Reminder:string};idle:number;power:string;root:string;dry:boolean;portable:boolean;warning:string;memory:number}
export type Props = {s:State;go:(page:string)=>void;run:(p:Promise<unknown>,message?:string)=>void}
export function useTimeString(d:Date){return d.toLocaleTimeString('zh-CN',{hour12:false})}
