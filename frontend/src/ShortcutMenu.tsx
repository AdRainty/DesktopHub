import { useLayoutEffect, useRef, useState, type MouseEvent } from "react";
import {
  AppWindow,
  ArrowUpRight,
  CodeXml,
  Copy,
  FolderOpen,
  PanelsTopLeft,
  ShieldCheck,
  type LucideIcon,
} from "lucide-react";
import { api, type Item, type Props } from "./api";
import "./shortcut-menu.css";

type Action = { ID: string; Title: string };
type Popup = {
  item: Item;
  owner: HTMLElement;
  x: number;
  y: number;
  actions: Action[];
};

const icons: Record<string, LucideIcon> = {
  open: ArrowUpRight,
  runas: ShieldCheck,
  code: CodeXml,
  openwith: PanelsTopLeft,
  pickapp: AppWindow,
  folder: FolderOpen,
  copy: Copy,
};

// Keep the panel's menu in its own WebView so blur and Escape have the
// same owner as the clicked row. The tray process owns the list of actions.
export function useShortcutMenu(run: Props["run"]) {
  const [popup, setPopup] = useState<Popup>();
  const node = useRef<HTMLDivElement>(null);
  const request = useRef(0);

  function close() {
    request.current++;
    setPopup(undefined);
  }

  function showMenu(e: MouseEvent<HTMLElement>, item: Item) {
    if (item.Kind === "仅登记" || item.Kind === "命令") return;
    e.preventDefault();
    const owner = e.currentTarget;
    const rect = owner.getBoundingClientRect();
    const keyboard = e.clientX === 0 && e.clientY === 0;
    const x = keyboard ? rect.left + 16 : e.clientX,
      y = keyboard ? rect.bottom : e.clientY;
    const serial = ++request.current;
    setPopup({ owner, x, y, item, actions: [] });
    run(
      api
        .ShortcutMenu(item.ID)
        .then((actions: Action[] | null) => {
          if (request.current !== serial) return;
          if (actions?.length && owner.isConnected)
            setPopup({ owner, x, y, item, actions });
          else close();
        })
        .catch((e: unknown) => {
          if (request.current === serial) close();
          throw e;
        }),
    );
  }

  useLayoutEffect(() => {
    if (!popup) return;
    const el = node.current;
    if (el) {
      const fit = (p: number, size: number, limit: number) =>
        Math.max(8, Math.min(p, limit - size - 8));
      el.style.left = fit(popup.x, el.offsetWidth, window.innerWidth) + "px";
      el.style.top = fit(popup.y, el.offsetHeight, window.innerHeight) + "px";
      el.querySelector("button")?.focus({ preventScroll: true });
    }
    const outside = (e: Event) => {
      if (!el?.contains(e.target as Node)) close();
    };
    const key = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.preventDefault();
        close();
        const trigger = popup.owner.matches("button")
          ? popup.owner
          : popup.owner.querySelector("button");
        trigger?.focus({ preventScroll: true });
      } else if (e.key === "Tab") close();
    };
    document.addEventListener("pointerdown", outside, true);
    document.addEventListener("scroll", outside, true);
    window.addEventListener("blur", close);
    window.addEventListener("resize", close);
    window.addEventListener("keydown", key);
    return () => {
      document.removeEventListener("pointerdown", outside, true);
      document.removeEventListener("scroll", outside, true);
      window.removeEventListener("blur", close);
      window.removeEventListener("resize", close);
      window.removeEventListener("keydown", key);
    };
  }, [popup]);

  const menu = popup && popup.actions.length > 0 && (
    <div
      className="shortcut-menu"
      ref={node}
      role="menu"
      aria-label={popup.item.Name}
      onContextMenu={(e) => e.preventDefault()}
      onKeyDown={(e) => {
        const buttons = Array.from(e.currentTarget.querySelectorAll("button"));
        const i = buttons.indexOf(document.activeElement as HTMLButtonElement);
        let next: number;
        switch (e.key) {
          case "ArrowDown":
            next = i + 1;
            break;
          case "ArrowUp":
            next = i - 1;
            break;
          case "Home":
            next = 0;
            break;
          case "End":
            next = buttons.length - 1;
            break;
          default:
            return;
        }
        e.preventDefault();
        buttons[(next + buttons.length) % buttons.length].focus();
      }}
    >
      {popup.actions.map(({ ID, Title }, i) => {
        if (!ID) return <hr key={i} role="separator" />;
        const Icon = icons[ID] ?? ArrowUpRight;
        return (
          <button
            type="button"
            key={ID}
            role="menuitem"
            tabIndex={-1}
            onClick={() => {
              close();
              run(api.ShortcutAction(popup.item.ID, ID));
            }}
          >
            <Icon aria-hidden="true" />
            {Title}
          </button>
        );
      })}
    </div>
  );
  return { menu, showMenu };
}
