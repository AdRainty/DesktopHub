export const api = (window as any).go.app.API
export const host = (window as any).runtime
export type State = {cfg:{Theme:string;Hotkey:string};root:string;dry:boolean;portable:boolean;warning:string;memory:number}
export type Props = {s:State;go:(page:string)=>void;run:(p:Promise<unknown>,message?:string)=>void}
export function useTimeString(d:Date){return d.toLocaleTimeString('zh-CN',{hour12:false})}
