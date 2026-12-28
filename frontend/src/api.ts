const client = (window as any).go.panel.Client;
export const api = new Proxy(client, {
  get: (target, method: string) =>
    target[method] || ((...args: unknown[]) => client.Call(method, args)),
});
export const host = (window as any).runtime;
export type Schedule = {
  Enabled: boolean;
  CatchUp: boolean;
  Daily: string;
  Weekly: string[];
  Reminders: number[];
};
export type Power = {
  Enabled: boolean;
  Mode: string;
  Interval: number;
  ScrollInterval: number;
  RestoreScrollLock: boolean;
};
export type CaptureOptions = {
  SnipKey: string;
  RecordKey: string;
  Directory: string;
  FPS: number;
  Cursor: boolean;
};
export type Item = {
  ID: string;
  Name: string;
  Target: string;
  Kind: string;
  Source: string;
  Alias: string;
  Keywords: string;
  Icon: string;
  Dir: string;
  Args: string;
  Pinned: boolean;
  Last?: number;
};
export type State = {
  loading: Partial<
    Record<
      | "store"
      | "autostart"
      | "power"
      | "shortcuts"
      | "capture"
      | "index"
      | "plugins",
      boolean
    >
  >;
  capture: {
    Phase:
      | ""
      | "snip"
      | "record"
      | "starting"
      | "recording"
      | "paused"
      | "finishing";
    SnipIssue: string;
    RecordIssue: string;
    Issue: string;
    Directory: string;
    LastFile: string;
    Pins: number;
  };
  autostart: boolean;
  files: {
    active: string;
    reason: string;
    status: {
      State: string;
      Issue: string;
      Count: number;
      Scanned: number;
      Reused: boolean;
      Skipped: number;
      Roots: string[];
    };
  };
  quick: { recent: Item[]; apps: number; scanning: boolean; hotErr: string };
  cfg: {
    Index: {
      Backend: string;
      Roots: string[];
      Exclude: string[];
      Extensions: string[];
      Rate: number;
      Hidden: boolean;
      Paused: boolean;
    };
    Theme: string;
    Hotkey: string;
    WebsiteIcons: boolean;
    Capture: CaptureOptions;
    Schedule: Schedule;
    Power: Power;
  };
  plan: {
    Authorized: boolean;
    Pending: boolean;
    Next: string;
    Source: string;
    Dates: Record<string, string>;
    Reminder: string;
  };
  idle: number;
  power: string;
  powerStats: {
    Sent: number;
    Failed: number;
    Skipped: number;
    Simulated: number;
    LastAt: string;
    Last: string;
    LogCount: number;
  };
  root: string;
  dry: boolean;
  portable: boolean;
  warning: string;
  memory: number;
};
export type Props = {
  s: State;
  go: (page: string, view?: "keepalive") => void;
  startInPowerLog?: boolean;
  run: (p: Promise<unknown>, message?: string) => void;
};
export function useTimeString(d: Date) {
  return d.toLocaleTimeString("zh-CN", { hour12: false });
}
