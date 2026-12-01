"use client";

// Chat markdown: a small GitHub-flavoured renderer that builds React elements
// (never innerHTML), so model output can't inject markup. Handles what agent
// replies actually use — paragraphs, headings, lists (nested), fenced code with
// a copy button, tables, quotes, rules, inline code/bold/italic/strike, links —
// and tolerates half-streamed input (an unclosed fence renders as code).

import { useState, type ReactNode } from "react";
import { CheckIcon, CopyIcon } from "@phosphor-icons/react";
import { cn } from "@/lib/utils";

type Block =
  | { t: "p"; lines: string[] }
  | { t: "h"; level: number; text: string }
  | { t: "code"; lang: string; code: string }
  | { t: "list"; ordered: boolean; start: number; items: ListItem[] }
  | { t: "table"; head: string[]; align: ("left" | "center" | "right" | null)[]; rows: string[][] }
  | { t: "quote"; blocks: Block[] }
  | { t: "hr" };
type ListItem = { text: string; children: Block[] };

const FENCE = /^\s{0,3}(`{3,}|~{3,})\s*([\w+#.-]*)/;
const HEADING = /^\s{0,3}(#{1,6})\s+(.*?)\s*#*\s*$/;
const HR = /^\s{0,3}([-*_])(\s*\1){2,}\s*$/;
const LIST = /^(\s*)([-*+]|\d{1,9}[.)])\s+(.*)$/;
const TABLE_SEP = /^\s*\|?\s*:?-{2,}:?\s*(\|\s*:?-{2,}:?\s*)*\|?\s*$/;
const QUOTE = /^\s{0,3}>\s?(.*)$/;

function splitRow(line: string): string[] {
  let s = line.trim();
  if (s.startsWith("|")) s = s.slice(1);
  if (s.endsWith("|") && !s.endsWith("\\|")) s = s.slice(0, -1);
  const cells: string[] = [];
  let cur = "";
  let inCode = false;
  for (let i = 0; i < s.length; i++) {
    const c = s[i];
    if (c === "`") inCode = !inCode;
    if (c === "\\" && s[i + 1] === "|") { cur += "|"; i++; continue; }
    if (c === "|" && !inCode) { cells.push(cur.trim()); cur = ""; continue; }
    cur += c;
  }
  cells.push(cur.trim());
  return cells;
}

function startsBlock(line: string, next?: string): boolean {
  return FENCE.test(line) || HEADING.test(line) || HR.test(line) || LIST.test(line) || QUOTE.test(line) ||
    (line.includes("|") && next !== undefined && TABLE_SEP.test(next));
}

function parse(src: string): Block[] {
  const lines = src.replace(/\r\n?/g, "\n").split("\n");
  const out: Block[] = [];
  let i = 0;
  while (i < lines.length) {
    const line = lines[i];
    if (!line.trim()) { i++; continue; }

    const fence = line.match(FENCE);
    if (fence) {
      const marker = fence[1];
      const body: string[] = [];
      i++;
      while (i < lines.length && !lines[i].trim().startsWith(marker)) body.push(lines[i++]);
      i++; // closing fence (or EOF while streaming)
      out.push({ t: "code", lang: fence[2] || "", code: body.join("\n") });
      continue;
    }
    const h = line.match(HEADING);
    if (h) { out.push({ t: "h", level: h[1].length, text: h[2] }); i++; continue; }
    if (HR.test(line)) { out.push({ t: "hr" }); i++; continue; }

    if (line.includes("|") && i + 1 < lines.length && TABLE_SEP.test(lines[i + 1])) {
      const head = splitRow(line);
      const align = splitRow(lines[i + 1]).map((c) => {
        const l = c.startsWith(":"), r = c.endsWith(":");
        return l && r ? "center" : r ? "right" : l ? "left" : null;
      });
      i += 2;
      const rows: string[][] = [];
      while (i < lines.length && lines[i].includes("|") && lines[i].trim()) rows.push(splitRow(lines[i++]));
      out.push({ t: "table", head, align, rows });
      continue;
    }

    if (QUOTE.test(line)) {
      const body: string[] = [];
      while (i < lines.length && QUOTE.test(lines[i])) body.push(lines[i++].match(QUOTE)![1]);
      out.push({ t: "quote", blocks: parse(body.join("\n")) });
      continue;
    }

    const li = line.match(LIST);
    if (li) {
      const baseIndent = li[1].length;
      const ordered = /\d/.test(li[2]);
      const items: ListItem[] = [];
      while (i < lines.length) {
        const m = lines[i].match(LIST);
        if (m && m[1].length <= baseIndent + 1 && /\d/.test(m[2]) === ordered) {
          items.push({ text: m[3], children: [] });
          i++;
          // continuation / nested content: indented lines until a blank + dedent
          const nested: string[] = [];
          while (i < lines.length) {
            const l = lines[i];
            if (!l.trim()) {
              const nxt = lines[i + 1];
              if (nxt !== undefined && nxt.match(/^(\s*)/)![1].length > baseIndent && nxt.trim()) { nested.push(""); i++; continue; }
              break;
            }
            const ind = l.match(/^(\s*)/)![1].length;
            if (ind > baseIndent + 1) { nested.push(l.slice(Math.min(ind, baseIndent + 2))); i++; continue; }
            if (!LIST.test(l) && !startsBlock(l, lines[i + 1])) { items[items.length - 1].text += "\n" + l.trim(); i++; continue; }
            break;
          }
          if (nested.length) items[items.length - 1].children = parse(nested.join("\n"));
          continue;
        }
        break;
      }
      out.push({ t: "list", ordered, start: ordered ? parseInt(li[2], 10) || 1 : 1, items });
      continue;
    }

    const para: string[] = [];
    while (i < lines.length && lines[i].trim() && !(para.length && startsBlock(lines[i], lines[i + 1]))) {
      if (!para.length && startsBlock(lines[i], lines[i + 1])) break;
      para.push(lines[i++]);
    }
    if (para.length) out.push({ t: "p", lines: para });
    else i++;
  }
  return out;
}

// ── inline ──

const SAFE_URL = /^(https?:\/\/|mailto:|\/(?!\/))/i;

function inline(text: string, key = "i"): ReactNode[] {
  const out: ReactNode[] = [];
  let rest = text;
  let n = 0;
  const push = (node: ReactNode) => out.push(typeof node === "string" ? node : <span key={`${key}-${n++}`}>{node}</span>);
  // order matters: code first (its content is literal), then links, then emphasis
  const re = /(`+)([^`\n]+?)\1|\[([^\]\n]+)\]\(([^)\s]+)(?:\s+"[^"]*")?\)|(https?:\/\/[^\s<>()]+[^\s<>().,;:!?'"\]])|\*\*([^*\n]+?)\*\*|__([^_\n]+?)__|~~([^~\n]+?)~~|(?<![\w*])\*(?!\s)([^*\n]+?)(?<!\s)\*(?![\w*])|(?<![\w])_(?!\s)([^_\n]+?)(?<!\s)_(?![\w])/;
  while (rest) {
    const m = rest.match(re);
    if (!m || m.index === undefined) { push(rest); break; }
    if (m.index > 0) push(rest.slice(0, m.index));
    const k = `${key}-${n++}`;
    if (m[2] !== undefined) {
      out.push(<code key={k} className="rounded-[5px] border border-[var(--dz-hairline)] bg-foreground/[0.05] px-[5px] py-[1px] font-mono text-[0.86em] text-foreground">{m[2]}</code>);
    } else if (m[3] !== undefined) {
      const href = m[4];
      out.push(SAFE_URL.test(href)
        ? <a key={k} href={href} target={href.startsWith("/") ? undefined : "_blank"} rel="noopener noreferrer" className="font-medium text-[var(--dz-green-strong)] underline decoration-current/30 underline-offset-2 hover:decoration-current dark:text-brand">{inline(m[3], k)}</a>
        : <span key={k}>{m[3]}</span>);
    } else if (m[5] !== undefined) {
      out.push(<a key={k} href={m[5]} target="_blank" rel="noopener noreferrer" className="break-all font-medium text-[var(--dz-green-strong)] underline decoration-current/30 underline-offset-2 hover:decoration-current dark:text-brand">{m[5]}</a>);
    } else if (m[6] !== undefined || m[7] !== undefined) {
      out.push(<strong key={k} className="font-semibold text-foreground">{inline(m[6] ?? m[7], k)}</strong>);
    } else if (m[8] !== undefined) {
      out.push(<del key={k}>{inline(m[8], k)}</del>);
    } else {
      out.push(<em key={k}>{inline(m[9] ?? m[10], k)}</em>);
    }
    rest = rest.slice(m.index + m[0].length);
  }
  return out;
}

function lines(ls: string[], key: string): ReactNode[] {
  const out: ReactNode[] = [];
  ls.forEach((l, i) => {
    if (i) out.push(<br key={`${key}-br${i}`} />);
    out.push(...inline(l, `${key}-${i}`));
  });
  return out;
}

// ── blocks ──

function CodeBlock({ lang, code }: { lang: string; code: string }) {
  const [copied, setCopied] = useState(false);
  const copy = () => {
    navigator.clipboard?.writeText(code).then(() => { setCopied(true); setTimeout(() => setCopied(false), 1400); }).catch(() => {});
  };
  return (
    <div className="my-3 overflow-hidden rounded-[10px] border border-[var(--dz-hairline)] bg-foreground/[0.03] dark:bg-white/[0.03]">
      <div className="flex h-8 items-center justify-between border-b border-[var(--dz-hairline)] pl-3 pr-1.5">
        <span className="font-mono text-[11px] text-muted-foreground">{lang || "text"}</span>
        <button type="button" onClick={copy} className="inline-flex items-center gap-1 rounded-md px-1.5 py-1 text-[11.5px] text-muted-foreground transition-colors hover:bg-foreground/[0.06] hover:text-foreground">
          {copied ? <CheckIcon className="h-3.5 w-3.5 text-emerald-500" /> : <CopyIcon className="h-3.5 w-3.5" />}
          {copied ? "Copied" : "Copy"}
        </button>
      </div>
      <pre className="overflow-x-auto px-3.5 py-3 font-mono text-[12.5px] leading-[1.65] text-foreground/90"><code>{code}</code></pre>
    </div>
  );
}

function renderBlocks(blocks: Block[], key: string): ReactNode[] {
  return blocks.map((b, i) => {
    const k = `${key}-${i}`;
    switch (b.t) {
      case "p":
        return <p key={k} className="my-2.5 first:mt-0 last:mb-0">{lines(b.lines, k)}</p>;
      case "h": {
        const cls = b.level <= 2 ? "mt-5 mb-2 text-[15.5px] font-semibold tracking-[-0.01em]" : "mt-4 mb-1.5 text-[14px] font-semibold";
        return <p key={k} role="heading" aria-level={b.level} className={cn(cls, "text-foreground first:mt-0")}>{inline(b.text, k)}</p>;
      }
      case "hr":
        return <hr key={k} className="my-4 border-[var(--dz-hairline)]" />;
      case "code":
        return <CodeBlock key={k} lang={b.lang} code={b.code} />;
      case "quote":
        return <blockquote key={k} className="my-3 border-l-2 border-brand/40 pl-3.5 text-muted-foreground">{renderBlocks(b.blocks, k)}</blockquote>;
      case "list": {
        const Tag = b.ordered ? "ol" : "ul";
        return (
          <Tag key={k} start={b.ordered && b.start !== 1 ? b.start : undefined}
            className={cn("my-2.5 space-y-1 pl-5 first:mt-0 last:mb-0", b.ordered ? "list-decimal marker:text-muted-foreground" : "list-disc marker:text-foreground/35")}>
            {b.items.map((it, j) => (
              <li key={`${k}-${j}`} className="pl-1">
                {lines(it.text.split("\n"), `${k}-${j}`)}
                {it.children.length > 0 && <div className="[&>*]:my-1.5">{renderBlocks(it.children, `${k}-${j}c`)}</div>}
              </li>
            ))}
          </Tag>
        );
      }
      case "table":
        return (
          <div key={k} className="my-3 overflow-x-auto rounded-[10px] border border-[var(--dz-hairline)]">
            <table className="w-full border-collapse text-[13px]">
              <thead className="bg-foreground/[0.035]">
                <tr>{b.head.map((c, j) => (
                  <th key={j} style={{ textAlign: b.align[j] ?? "left" }} className="whitespace-nowrap border-b border-[var(--dz-hairline)] px-3 py-2 font-medium text-foreground">{inline(c, `${k}h${j}`)}</th>
                ))}</tr>
              </thead>
              <tbody>{b.rows.map((r, ri) => (
                <tr key={ri} className="border-b border-[var(--dz-hairline)] last:border-0">
                  {b.head.map((_, j) => (
                    <td key={j} style={{ textAlign: b.align[j] ?? "left" }} className="px-3 py-2 align-top text-foreground/85">{inline(r[j] ?? "", `${k}r${ri}c${j}`)}</td>
                  ))}
                </tr>
              ))}</tbody>
            </table>
          </div>
        );
    }
  });
}

export function Markdown({ text, className }: { text: string; className?: string }) {
  return <div className={cn("text-[14px] leading-[1.7] text-foreground/90 [overflow-wrap:anywhere]", className)}>{renderBlocks(parse(text), "md")}</div>;
}

export const __test = { parse };
