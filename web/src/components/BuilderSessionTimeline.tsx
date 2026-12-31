import { ReactNode, useMemo, useState } from 'react';
import {
  AlertCircle,
  ArrowRight,
  Check,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  Copy,
  FileCode2,
  FlaskConical,
  Layers,
  Loader2,
  Rocket,
} from 'lucide-react';
import { BuilderWorkspaceDiff } from '../api';

export interface SessionTextPart {
  kind: 'text';
  id: string;
  text: string;
}

export interface SessionToolPart {
  kind: 'tool';
  id: string;
  rawName: string;
  input?: string;
  output?: string;
  status: 'running' | 'done' | 'error';
  startedAt?: number;
  endedAt?: number;
}

export type SessionPart = SessionTextPart | SessionToolPart;

export interface SessionTurn {
  id: string;
  role: 'user' | 'assistant';
  text?: string;
  parts?: SessionPart[];
  status?: 'running' | 'succeeded' | 'failed' | 'canceled';
  engineName?: string;
  phaseHint?: string;
  startedAtMs?: number;
  durationMs?: number;
  error?: string;
  diff?: BuilderWorkspaceDiff | null;
}

interface ParsedStepItem {
  title: string;
  status: 'completed' | 'in_progress' | 'pending';
}

type ToolBucket = 'read' | 'edit' | 'mcp' | 'cmd' | 'other';

type TimelineBlock =
  | { kind: 'text'; id: string; text: string }
  | { kind: 'steps'; id: string; steps: ParsedStepItem[] }
  | { kind: 'tool_group'; id: string; items: SessionToolPart[] };

interface BuilderSessionTimelineProps {
  turns: SessionTurn[];
  isZh: boolean;
  elapsedSec: number;
  onOpenDryRun: (pipelineId?: string) => void;
  onOpenReleases?: (pipelineId?: string) => void;
  onNavigateDashboard: () => void;
  endRef?: React.RefObject<HTMLDivElement | null>;
}

function formatElapsedSec(totalSec: number): string {
  const s = Math.max(0, Math.floor(totalSec));
  const m = Math.floor(s / 60);
  const rem = s % 60;
  return `${String(m).padStart(2, '0')}:${String(rem).padStart(2, '0')}`;
}

function safeParseJson(raw?: string): Record<string, unknown> | null {
  if (!raw) return null;
  const trimmed = raw.trim();
  if (!trimmed.startsWith('{') && !trimmed.startsWith('[')) return null;
  try {
    const parsed = JSON.parse(trimmed);
    if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
      return parsed as Record<string, unknown>;
    }
    return null;
  } catch {
    return null;
  }
}

function normalizeToolName(rawName: string): string {
  return (rawName || '').trim().replace(/^mcp__chartrun__/, 'chartrun.');
}

function isStepTool(rawName: string): boolean {
  const n = rawName.toLowerCase();
  return n === 'update_steps' || n === 'todo_write' || n === 'todowrite' || n === 'plan_update';
}

function isFocusTool(rawName: string): boolean {
  const n = rawName.toLowerCase();
  return n === 'update_focus' || n === 'set_focus';
}

function parseStepsFromTool(part: SessionToolPart): ParsedStepItem[] {
  const obj = safeParseJson(part.input);
  if (!obj) return [];
  const rawSteps = obj.steps ?? obj.todos ?? obj.items;
  if (!Array.isArray(rawSteps)) return [];
  const out: ParsedStepItem[] = [];
  for (const item of rawSteps) {
    if (!item || typeof item !== 'object') continue;
    const rec = item as Record<string, unknown>;
    const title = String(rec.title ?? rec.content ?? rec.text ?? rec.step ?? '').trim();
    if (!title) continue;
    const rawStatus = String(rec.status ?? '').toLowerCase();
    const status: ParsedStepItem['status'] =
      rawStatus === 'completed' || rawStatus === 'done'
        ? 'completed'
        : rawStatus === 'in_progress' || rawStatus === 'running' || rawStatus === 'active'
          ? 'in_progress'
          : 'pending';
    out.push({ title, status });
  }
  return out;
}

function parseFocusFromTool(part: SessionToolPart): string {
  const obj = safeParseJson(part.input);
  if (!obj) return '';
  const text = String(obj.focus ?? obj.title ?? obj.message ?? obj.summary ?? '').trim();
  return text.slice(0, 90);
}

function classifyToolBucket(rawName: string): ToolBucket {
  const lower = rawName.toLowerCase();
  if (
    lower === 'call_mcp_tool' ||
    lower.startsWith('mcp__') ||
    lower.startsWith('chartrun.') ||
    lower.includes('mcp_tool') ||
    lower.includes('mcptool')
  ) {
    return 'mcp';
  }
  if (
    lower === 'read_file' ||
    lower === 'view_file' ||
    lower === 'list_dir' ||
    lower === 'find_by_name' ||
    lower === 'grep_search' ||
    lower === 'glob' ||
    lower === 'read' ||
    lower === 'grep' ||
    lower === 'find' ||
    lower.includes('read_file') ||
    lower.includes('list_dir')
  ) {
    return 'read';
  }
  if (
    lower === 'edit_file' ||
    lower === 'write_file' ||
    lower === 'write_to_file' ||
    lower === 'replace_file_content' ||
    lower === 'multi_replace_file_content' ||
    lower === 'file_change' ||
    lower === 'apply_patch' ||
    lower === 'edit' ||
    lower === 'write'
  ) {
    return 'edit';
  }
  if (
    lower === 'run_command' ||
    lower === 'command_execution' ||
    lower === 'bash' ||
    lower === 'shell' ||
    lower === 'exec_command'
  ) {
    return 'cmd';
  }
  return 'other';
}

function shortenPath(raw: string): string {
  const cleaned = raw.trim().replace(/^file:\/\//, '');
  const parts = cleaned.split('/').filter(Boolean);
  if (parts.length <= 2) return cleaned;
  return parts.slice(-2).join('/');
}

function extractToolTarget(part: SessionToolPart): string {
  const norm = normalizeToolName(part.rawName);
  const obj = safeParseJson(part.input);
  if (obj) {
    const mcpTool = obj.ToolName ?? obj.tool_name ?? obj.toolName ?? obj.name;
    if (typeof mcpTool === 'string' && mcpTool.trim()) {
      return normalizeToolName(mcpTool);
    }
    const pathVal =
      obj.AbsolutePath ??
      obj.TargetFile ??
      obj.DirectoryPath ??
      obj.SearchDirectory ??
      obj.SearchPath ??
      obj.Path ??
      obj.path ??
      obj.file_path ??
      obj.file ??
      obj.filename;
    if (typeof pathVal === 'string' && pathVal.trim()) {
      return shortenPath(pathVal);
    }
    const cmdVal = obj.CommandLine ?? obj.command ?? obj.cmd;
    if (typeof cmdVal === 'string' && cmdVal.trim()) {
      const oneLine = cmdVal.trim().replace(/\s+/g, ' ');
      return oneLine.length > 56 ? `${oneLine.slice(0, 56)}…` : oneLine;
    }
    const queryVal = obj.Query ?? obj.query ?? obj.Pattern ?? obj.pattern ?? obj.toolSummary;
    if (typeof queryVal === 'string' && queryVal.trim()) {
      const oneLine = queryVal.trim().replace(/\s+/g, ' ');
      return oneLine.length > 48 ? `${oneLine.slice(0, 48)}…` : oneLine;
    }
  }
  if (norm && norm !== 'call_mcp_tool' && norm !== 'read_file' && norm !== 'run_command') {
    return norm;
  }
  return '';
}

function getBucketVerb(bucket: ToolBucket, isZh: boolean): string {
  switch (bucket) {
    case 'read':
      return isZh ? '读取' : 'Read';
    case 'edit':
      return isZh ? '修改' : 'Edit';
    case 'mcp':
      return isZh ? '调用 MCP' : 'MCP';
    case 'cmd':
      return isZh ? '执行命令' : 'Run';
    default:
      return isZh ? '调用工具' : 'Tool';
  }
}

function getRunningPhaseLabel(bucket: ToolBucket, isZh: boolean): string {
  switch (bucket) {
    case 'read':
      return isZh ? '正在读取工作区文件' : 'Reading workspace files';
    case 'edit':
      return isZh ? '正在修改报表配置' : 'Updating report files';
    case 'mcp':
      return isZh ? '正在调用 MCP 工具' : 'Calling MCP tools';
    case 'cmd':
      return isZh ? '正在执行校验命令' : 'Running command';
    default:
      return isZh ? '正在执行工具' : 'Running tools';
  }
}

function formatCoarseBreakdown(items: SessionToolPart[], isZh: boolean): string {
  const counts: Record<ToolBucket, number> = { read: 0, edit: 0, mcp: 0, cmd: 0, other: 0 };
  for (const item of items) {
    counts[classifyToolBucket(item.rawName)] += 1;
  }
  const segments: string[] = [];
  if (counts.read > 0) segments.push(isZh ? `读取 ${counts.read}` : `Read ${counts.read}`);
  if (counts.mcp > 0) segments.push(`MCP ${counts.mcp}`);
  if (counts.edit > 0) segments.push(isZh ? `修改 ${counts.edit}` : `Edit ${counts.edit}`);
  if (counts.cmd > 0) segments.push(isZh ? `命令 ${counts.cmd}` : `Cmd ${counts.cmd}`);
  if (counts.other > 0) segments.push(isZh ? `其他 ${counts.other}` : `Other ${counts.other}`);
  return segments.join(' · ');
}

function buildTimeline(parts: SessionPart[]): { blocks: TimelineBlock[]; latestFocus: string } {
  const blocks: TimelineBlock[] = [];
  let latestFocus = '';
  let stepsBlockIndex = -1;

  for (const part of parts) {
    if (part.kind === 'text') {
      if (!part.text) continue;
      const prev = blocks[blocks.length - 1];
      if (prev && prev.kind === 'text') {
        prev.text += part.text;
      } else {
        blocks.push({ kind: 'text', id: part.id, text: part.text });
      }
      continue;
    }

    if (isFocusTool(part.rawName)) {
      const f = parseFocusFromTool(part);
      if (f) latestFocus = f;
      continue;
    }

    if (isStepTool(part.rawName)) {
      const parsed = parseStepsFromTool(part);
      if (parsed.length > 0) {
        if (stepsBlockIndex >= 0) {
          const existing = blocks[stepsBlockIndex];
          if (existing && existing.kind === 'steps') {
            existing.steps = parsed;
          }
        } else {
          stepsBlockIndex = blocks.length;
          blocks.push({ kind: 'steps', id: part.id, steps: parsed });
        }
      }
      continue;
    }

    const prev = blocks[blocks.length - 1];
    if (prev && prev.kind === 'tool_group') {
      prev.items.push(part);
    } else {
      blocks.push({ kind: 'tool_group', id: `tg-${part.id}`, items: [part] });
    }
  }

  return { blocks, latestFocus };
}

function renderInlineMarkdown(text: string): ReactNode[] {
  const nodes: ReactNode[] = [];
  const tokenRegex = /(`[^`]+`|\*\*[^*]+\*\*|\[[^\]]+\]\([^)]+\))/g;
  let lastIndex = 0;
  let match: RegExpExecArray | null;
  let keyIdx = 0;

  while ((match = tokenRegex.exec(text)) !== null) {
    if (match.index > lastIndex) {
      nodes.push(text.slice(lastIndex, match.index));
    }
    const token = match[0];
    if (token.startsWith('`') && token.endsWith('`')) {
      nodes.push(
        <code
          key={`ic-${keyIdx++}`}
          className="rounded bg-slate-100 px-1 py-0.5 font-mono text-[12px] text-slate-800"
        >
          {token.slice(1, -1)}
        </code>,
      );
    } else if (token.startsWith('**') && token.endsWith('**')) {
      nodes.push(
        <strong key={`b-${keyIdx++}`} className="font-semibold text-slate-900">
          {token.slice(2, -2)}
        </strong>,
      );
    } else if (token.startsWith('[')) {
      const linkMatch = /^\[([^\]]+)\]\(([^)]+)\)$/.exec(token);
      if (linkMatch) {
        const [, label, href] = linkMatch;
        if (/^https?:\/\//i.test(href)) {
          nodes.push(
            <a
              key={`a-${keyIdx++}`}
              href={href}
              target="_blank"
              rel="noreferrer"
              className="text-emerald-700 underline underline-offset-2 hover:text-emerald-800"
            >
              {label}
            </a>,
          );
        } else {
          nodes.push(
            <code
              key={`fl-${keyIdx++}`}
              title={href.replace(/^file:\/\//, '')}
              className="rounded bg-slate-100 px-1 py-0.5 font-mono text-[12px] text-slate-700"
            >
              {label}
            </code>,
          );
        }
      } else {
        nodes.push(token);
      }
    }
    lastIndex = match.index + token.length;
  }

  if (lastIndex < text.length) {
    nodes.push(text.slice(lastIndex));
  }
  return nodes;
}

function splitTableRow(line: string): string[] {
  const trimmed = line.trim().replace(/^\|/, '').replace(/\|$/, '');
  return trimmed.split('|').map((cell) => cell.trim());
}

function isTableSeparator(line: string): boolean {
  const trimmed = line.trim();
  if (!trimmed.includes('|') || !trimmed.includes('-')) return false;
  const cells = splitTableRow(trimmed);
  return cells.length > 0 && cells.every((c) => /^:?-{2,}:?$/.test(c));
}

function SimpleMarkdown({ content }: { content: string }) {
  const blocks = useMemo(() => {
    const out: Array<
      | { type: 'code'; lang: string; code: string }
      | { type: 'heading'; level: number; text: string }
      | { type: 'table'; headers: string[]; rows: string[][] }
      | { type: 'ul'; items: string[] }
      | { type: 'ol'; items: string[] }
      | { type: 'p'; lines: string[] }
    > = [];

    const lines = content.replace(/\r\n/g, '\n').split('\n');
    let i = 0;

    while (i < lines.length) {
      const line = lines[i];

      if (line.trim().startsWith('```')) {
        const lang = line.trim().slice(3).trim();
        const codeLines: string[] = [];
        i += 1;
        while (i < lines.length && !lines[i].trim().startsWith('```')) {
          codeLines.push(lines[i]);
          i += 1;
        }
        i += 1;
        out.push({ type: 'code', lang, code: codeLines.join('\n') });
        continue;
      }

      if (!line.trim()) {
        i += 1;
        continue;
      }

      const headingMatch = /^(#{1,3})\s+(.+)$/.exec(line.trim());
      if (headingMatch) {
        out.push({ type: 'heading', level: headingMatch[1].length, text: headingMatch[2] });
        i += 1;
        continue;
      }

      // Markdown table: header row + separator row + 0..N body rows
      if (line.includes('|') && i + 1 < lines.length && isTableSeparator(lines[i + 1])) {
        const headers = splitTableRow(line);
        i += 2;
        const rows: string[][] = [];
        while (i < lines.length && lines[i].trim() && lines[i].includes('|')) {
          rows.push(splitTableRow(lines[i]));
          i += 1;
        }
        out.push({ type: 'table', headers, rows });
        continue;
      }

      if (/^[-*]\s+/.test(line.trim())) {
        const items: string[] = [];
        while (i < lines.length && /^[-*]\s+/.test(lines[i].trim())) {
          items.push(lines[i].trim().replace(/^[-*]\s+/, ''));
          i += 1;
        }
        out.push({ type: 'ul', items });
        continue;
      }

      if (/^\d+\.\s+/.test(line.trim())) {
        const items: string[] = [];
        while (i < lines.length && /^\d+\.\s+/.test(lines[i].trim())) {
          items.push(lines[i].trim().replace(/^\d+\.\s+/, ''));
          i += 1;
        }
        out.push({ type: 'ol', items });
        continue;
      }

      const paraLines: string[] = [];
      while (
        i < lines.length &&
        lines[i].trim() &&
        !lines[i].trim().startsWith('```') &&
        !/^(#{1,3})\s+/.test(lines[i].trim()) &&
        !(lines[i].includes('|') && i + 1 < lines.length && isTableSeparator(lines[i + 1])) &&
        !/^[-*]\s+/.test(lines[i].trim()) &&
        !/^\d+\.\s+/.test(lines[i].trim())
      ) {
        paraLines.push(lines[i]);
        i += 1;
      }
      if (paraLines.length > 0) {
        out.push({ type: 'p', lines: paraLines });
      }
    }

    return out;
  }, [content]);

  return (
    <div className="space-y-2 text-[13px] leading-[1.6] text-slate-800">
      {blocks.map((b, idx) => {
        if (b.type === 'code') {
          return (
            <pre
              key={idx}
              className="overflow-x-auto rounded-lg border border-slate-200/80 bg-slate-50 px-3 py-2 font-mono text-[12px] leading-relaxed text-slate-800"
            >
              <code>{b.code}</code>
            </pre>
          );
        }
        if (b.type === 'heading') {
          return (
            <div
              key={idx}
              className={`font-semibold text-slate-900 ${
                b.level === 1 ? 'text-[14px]' : 'text-[13px]'
              }`}
            >
              {renderInlineMarkdown(b.text)}
            </div>
          );
        }
        if (b.type === 'table') {
          return (
            <div key={idx} className="overflow-x-auto rounded-lg border border-slate-200/80">
              <table className="w-full border-collapse text-left text-[12px]">
                <thead className="bg-slate-50/90 text-slate-600">
                  <tr>
                    {b.headers.map((h, j) => (
                      <th
                        key={j}
                        className="border-b border-slate-200/80 px-2.5 py-1.5 font-semibold whitespace-nowrap"
                      >
                        {renderInlineMarkdown(h)}
                      </th>
                    ))}
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-100 bg-white">
                  {b.rows.map((row, rIdx) => (
                    <tr key={rIdx}>
                      {b.headers.map((_, cIdx) => (
                        <td key={cIdx} className="px-2.5 py-1.5 align-top text-slate-700">
                          {renderInlineMarkdown(row[cIdx] || '')}
                        </td>
                      ))}
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          );
        }
        if (b.type === 'ul') {
          return (
            <ul key={idx} className="list-disc space-y-1 pl-4 text-slate-800">
              {b.items.map((item, j) => (
                <li key={j}>{renderInlineMarkdown(item)}</li>
              ))}
            </ul>
          );
        }
        if (b.type === 'ol') {
          return (
            <ol key={idx} className="list-decimal space-y-1 pl-4 text-slate-800">
              {b.items.map((item, j) => (
                <li key={j}>{renderInlineMarkdown(item)}</li>
              ))}
            </ol>
          );
        }
        return (
          <p key={idx} className="whitespace-pre-wrap break-words">
            {b.lines.map((ln, j) => (
              <span key={j}>
                {j > 0 ? '\n' : ''}
                {renderInlineMarkdown(ln)}
              </span>
            ))}
          </p>
        );
      })}
    </div>
  );
}

function ToolGroupFold({
  items,
  isZh,
}: {
  items: SessionToolPart[];
  isZh: boolean;
}) {
  const [expanded, setExpanded] = useState(false);
  const [openDetailId, setOpenDetailId] = useState<string | null>(null);
  const [copiedId, setCopiedId] = useState<string | null>(null);

  const runningItem = [...items].reverse().find((it) => it.status === 'running');
  const errorCount = items.filter((it) => it.status === 'error').length;
  const isSingle = items.length === 1;
  const singleItem = isSingle ? items[0] : null;
  const singleTarget = singleItem
    ? extractToolTarget(singleItem) || normalizeToolName(singleItem.rawName)
    : '';
  const singleBucket = singleItem ? classifyToolBucket(singleItem.rawName) : 'other';

  const breakdown = useMemo(() => formatCoarseBreakdown(items, isZh), [items, isZh]);

  const handleToggleGroup = () => {
    setExpanded((prev) => {
      if (prev) setOpenDetailId(null);
      return !prev;
    });
  };

  const handleCopyText = async (id: string, text: string) => {
    try {
      await navigator.clipboard.writeText(text);
      setCopiedId(id);
      window.setTimeout(() => setCopiedId((cur) => (cur === id ? null : cur)), 1500);
    } catch {
      // ignore clipboard errors
    }
  };

  return (
    <div className="my-1">
      {/* Airhelm-style borderless single-line fold bar */}
      <button
        type="button"
        onClick={handleToggleGroup}
        aria-expanded={expanded}
        className="group inline-flex max-w-full cursor-pointer items-center gap-1.5 rounded-md py-1 text-left text-[13px] text-slate-500 transition-colors hover:text-slate-800"
      >
        {runningItem ? (
          <Loader2 className="h-3.5 w-3.5 shrink-0 animate-spin text-emerald-600" />
        ) : (
          <span className="inline-flex h-3.5 w-3.5 shrink-0 items-center justify-center text-slate-500 group-hover:text-slate-600">
            {expanded ? <ChevronDown className="h-3.5 w-3.5" /> : <ChevronRight className="h-3.5 w-3.5" />}
          </span>
        )}

        <span className="min-w-0 truncate">
          {isSingle && singleItem ? (
            <>
              <span>
                {singleItem.status === 'running'
                  ? isZh
                    ? `正在${getBucketVerb(singleBucket, true)} `
                    : `${getBucketVerb(singleBucket, false)} `
                  : singleItem.status === 'error'
                    ? isZh
                      ? `${getBucketVerb(singleBucket, true)}失败 `
                      : `${getBucketVerb(singleBucket, false)} failed `
                    : isZh
                      ? `已${getBucketVerb(singleBucket, true)} `
                      : `${getBucketVerb(singleBucket, false)} `}
              </span>
              <span className="font-mono text-[12px] text-slate-600">{singleTarget}</span>
            </>
          ) : runningItem ? (
            <>
              <span className="font-medium text-slate-700">
                {getRunningPhaseLabel(classifyToolBucket(runningItem.rawName), isZh)}
              </span>
              <span className="ml-1.5 text-slate-500">
                {isZh ? `· 已执行 ${items.length} 步` : `· ${items.length} steps`}
              </span>
            </>
          ) : (
            <>
              <span className="font-medium text-slate-600">
                {isZh ? `已执行 ${items.length} 步` : `${items.length} steps`}
              </span>
              {breakdown && (
                <span className="ml-1.5 text-slate-500">
                  {isZh ? `（${breakdown}）` : `(${breakdown})`}
                </span>
              )}
            </>
          )}
        </span>

        {errorCount > 0 && !isSingle && (
          <span className="shrink-0 rounded bg-rose-50 px-1.5 py-0.5 text-[11px] font-medium text-rose-600">
            {isZh ? `${errorCount} 失败` : `${errorCount} failed`}
          </span>
        )}

        {runningItem && (
          <span className="inline-flex shrink-0 items-center text-slate-500">
            {expanded ? <ChevronDown className="h-3.5 w-3.5" /> : <ChevronRight className="h-3.5 w-3.5" />}
          </span>
        )}
      </button>

      {/* Expandable Airhelm-style compact indented tool tree */}
      {expanded && (
        <div className="mt-1 ml-1.5 max-h-[240px] space-y-0.5 overflow-y-auto border-l border-slate-200/80 pl-3">
          {items.map((item) => {
            const bucket = classifyToolBucket(item.rawName);
            const target = extractToolTarget(item) || normalizeToolName(item.rawName);
            const hasPayload = Boolean(item.input?.trim() || item.output?.trim());
            const isDetailOpen = openDetailId === item.id;

            return (
              <div key={item.id}>
                <button
                  type="button"
                  onClick={() => {
                    if (!hasPayload) return;
                    setOpenDetailId((cur) => (cur === item.id ? null : item.id));
                  }}
                  className={`flex w-full items-center gap-1.5 rounded px-1.5 py-1 text-left text-[12px] transition-colors ${
                    hasPayload ? 'cursor-pointer hover:bg-slate-100/70' : 'cursor-default'
                  }`}
                >
                  {item.status === 'running' ? (
                    <Loader2 className="h-3 w-3 shrink-0 animate-spin text-emerald-600" />
                  ) : item.status === 'error' ? (
                    <AlertCircle className="h-3 w-3 shrink-0 text-rose-500" />
                  ) : (
                    <span className="h-1.5 w-1.5 shrink-0 rounded-full bg-emerald-500/70" />
                  )}
                  <span className="shrink-0 text-slate-500">{getBucketVerb(bucket, isZh)}</span>
                  <span className="min-w-0 flex-1 truncate font-mono text-[12px] text-slate-700">
                    {target}
                  </span>
                  {hasPayload && (
                    <span className="shrink-0 text-slate-500">
                      {isDetailOpen ? (
                        <ChevronDown className="h-3 w-3" />
                      ) : (
                        <ChevronRight className="h-3 w-3" />
                      )}
                    </span>
                  )}
                </button>

                {isDetailOpen && hasPayload && (
                  <div className="my-1 ml-4 space-y-1.5 rounded-lg border border-slate-200/80 bg-slate-50/90 p-2 text-[11px]">
                    {item.input?.trim() && (
                      <div>
                        <div className="mb-0.5 flex items-center justify-between text-[11px] font-medium uppercase tracking-wide text-slate-500">
                          <span>Input</span>
                          <button
                            type="button"
                            onClick={() => void handleCopyText(`${item.id}-in`, item.input || '')}
                            className="inline-flex cursor-pointer items-center gap-0.5 text-slate-500 hover:text-slate-700"
                          >
                            {copiedId === `${item.id}-in` ? (
                              <Check className="h-2.5 w-2.5 text-emerald-600" />
                            ) : (
                              <Copy className="h-2.5 w-2.5" />
                            )}
                          </button>
                        </div>
                        <pre className="max-h-[120px] overflow-auto whitespace-pre-wrap break-all font-mono text-[11px] text-slate-700">
                          {item.input.trim()}
                        </pre>
                      </div>
                    )}
                    {item.output?.trim() && (
                      <div>
                        <div className="mb-0.5 flex items-center justify-between text-[11px] font-medium uppercase tracking-wide text-slate-500">
                          <span>Output</span>
                          <button
                            type="button"
                            onClick={() => void handleCopyText(`${item.id}-out`, item.output || '')}
                            className="inline-flex cursor-pointer items-center gap-0.5 text-slate-500 hover:text-slate-700"
                          >
                            {copiedId === `${item.id}-out` ? (
                              <Check className="h-2.5 w-2.5 text-emerald-600" />
                            ) : (
                              <Copy className="h-2.5 w-2.5" />
                            )}
                          </button>
                        </div>
                        <pre className="max-h-[140px] overflow-auto whitespace-pre-wrap break-all font-mono text-[11px] text-slate-700">
                          {item.output.trim()}
                        </pre>
                      </div>
                    )}
                  </div>
                )}
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
}

function StepsCard({ steps, isZh }: { steps: ParsedStepItem[]; isZh: boolean }) {
  const doneCount = steps.filter((s) => s.status === 'completed').length;
  return (
    <div className="my-1.5 rounded-lg border border-slate-200/75 bg-slate-50/70 px-3 py-2 text-[12px]">
      <div className="mb-1.5 flex items-center justify-between text-[11px] font-medium text-slate-500">
        <span>{isZh ? '执行步骤' : 'Steps'}</span>
        <span className="font-mono tabular-nums">
          {doneCount}/{steps.length}
        </span>
      </div>
      <div className="space-y-1">
        {steps.map((s, idx) => (
          <div key={idx} className="flex items-start gap-1.5 leading-snug">
            {s.status === 'completed' ? (
              <CheckCircle2 className="mt-0.5 h-3.5 w-3.5 shrink-0 text-emerald-600" />
            ) : s.status === 'in_progress' ? (
              <Loader2 className="mt-0.5 h-3.5 w-3.5 shrink-0 animate-spin text-emerald-600" />
            ) : (
              <span className="mt-1.5 h-1.5 w-1.5 shrink-0 rounded-full bg-slate-300" />
            )}
            <span
              className={
                s.status === 'completed'
                  ? 'text-slate-400 line-through'
                  : s.status === 'in_progress'
                    ? 'font-medium text-slate-800'
                    : 'text-slate-600'
              }
            >
              {s.title}
            </span>
          </div>
        ))}
      </div>
    </div>
  );
}

export function BuilderSessionTimeline({
  turns,
  isZh,
  elapsedSec,
  onOpenDryRun,
  onOpenReleases,
  onNavigateDashboard,
  endRef,
}: BuilderSessionTimelineProps) {
  return (
    <div className="min-h-[420px] max-h-[640px] flex-1 space-y-4 overflow-y-auto rounded-xl border border-slate-200/80 bg-white px-4 py-3.5">
      {turns.map((turn, turnIdx) => {
        if (turn.role === 'user') {
          return (
            <div key={turn.id} className="flex justify-end">
              <div className="max-w-[88%] rounded-xl rounded-br-sm bg-slate-100/90 px-3.5 py-2 text-[13px] leading-relaxed text-slate-800 whitespace-pre-wrap break-words">
                {turn.text}
              </div>
            </div>
          );
        }

        const isLastTurn = turnIdx === turns.length - 1;
        const isRunning = turn.status === 'running';
        const { blocks, latestFocus } = buildTimeline(turn.parts || []);
        const hasDiff = Boolean(
          turn.diff &&
            (turn.diff.changed_pipelines.length > 0 || turn.diff.changed_reports.length > 0),
        );
        const liveLabel =
          latestFocus ||
          turn.phaseHint ||
          (isZh ? '正在分析需求并调用工具…' : 'Analyzing requirements…');

        return (
          <div key={turn.id} className="space-y-2">
            {blocks.map((block) => {
              if (block.kind === 'tool_group') {
                return <ToolGroupFold key={block.id} items={block.items} isZh={isZh} />;
              }
              if (block.kind === 'steps') {
                return <StepsCard key={block.id} steps={block.steps} isZh={isZh} />;
              }
              return <SimpleMarkdown key={block.id} content={block.text} />;
            })}

            {/* Airhelm-style borderless pulsing live stage line */}
            {isRunning && (
              <div className="inline-flex items-center gap-2 pt-0.5 text-[12px] text-slate-500">
                <span className="h-2 w-2 shrink-0 animate-pulse rounded-full bg-emerald-500" />
                <span className="truncate">{liveLabel}</span>
                {isLastTurn && (
                  <span className="shrink-0 font-mono text-[11px] tabular-nums text-slate-500">
                    {formatElapsedSec(elapsedSec)}
                  </span>
                )}
              </div>
            )}

            {/* Turn error */}
            {turn.error && (
              <div className="flex items-start gap-2 rounded-lg border border-rose-200/80 bg-rose-50/70 px-3 py-2 text-[12px] text-rose-800">
                <AlertCircle className="mt-0.5 h-3.5 w-3.5 shrink-0 text-rose-600" />
                <span className="break-words">{turn.error}</span>
              </div>
            )}

            {/* Compact workspace diff card at end of turn */}
            {hasDiff && turn.diff && (
              <div className="space-y-2 rounded-xl border border-emerald-200/80 bg-emerald-50/50 p-3">
                <div className="flex items-center gap-1.5 text-[12px] font-semibold text-emerald-900">
                  <CheckCircle2 className="h-3.5 w-3.5 text-emerald-600" />
                  {isZh ? '工作区已更新' : 'Workspace Updated'}
                </div>
                <div className="space-y-1.5">
                  {turn.diff.changed_pipelines.map((item) => (
                    <div
                      key={item.id}
                      className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-emerald-200/60 bg-white px-2.5 py-1.5 text-xs"
                    >
                      <div className="flex min-w-0 items-center gap-1.5">
                        <FileCode2 className="h-3.5 w-3.5 shrink-0 text-emerald-600" />
                        <span className="truncate font-medium text-slate-900">
                          {item.title || item.id}
                        </span>
                        <span className="rounded bg-emerald-100/80 px-1.5 py-0.5 text-[11px] font-semibold text-emerald-800">
                          {item.action === 'created'
                            ? isZh
                              ? '新建'
                              : 'Created'
                            : isZh
                              ? '已修改'
                              : 'Modified'}
                        </span>
                      </div>
                      <div className="flex shrink-0 items-center gap-1.5">
                        <button
                          type="button"
                          onClick={() => onOpenDryRun(item.id)}
                          className="inline-flex cursor-pointer items-center gap-1 rounded-md cr-accent-bg px-2.5 py-1 text-[11px] font-semibold transition-colors cr-accent-bg-hover"
                        >
                          <FlaskConical className="h-3 w-3" />
                          {isZh ? '去沙盒试跑' : 'Dry-Run'}
                        </button>
                        {onOpenReleases && (
                          <button
                            type="button"
                            onClick={() => onOpenReleases(item.id)}
                            className="inline-flex cursor-pointer items-center gap-1 rounded-md border border-slate-200 bg-white px-2.5 py-1 text-[11px] font-semibold text-slate-700 transition-colors hover:bg-slate-50"
                          >
                            <Rocket className="h-3 w-3" />
                            {isZh ? '去版本发布' : 'Release'}
                          </button>
                        )}
                      </div>
                    </div>
                  ))}
                  {turn.diff.changed_reports.map((repName) => (
                    <div
                      key={repName}
                      className="flex items-center justify-between gap-2 rounded-lg border border-emerald-200/60 bg-white px-2.5 py-1.5 text-xs"
                    >
                      <div className="flex min-w-0 items-center gap-1.5">
                        <Layers className="h-3.5 w-3.5 shrink-0 text-emerald-600" />
                        <span className="truncate font-medium text-slate-900">{repName}</span>
                        <span className="rounded bg-slate-100 px-1.5 py-0.5 text-[11px] font-medium text-slate-600">
                          {isZh ? '组合报表' : 'Report'}
                        </span>
                      </div>
                      <button
                        type="button"
                        onClick={onNavigateDashboard}
                        className="inline-flex shrink-0 cursor-pointer items-center gap-1 rounded-md border border-slate-200 bg-white px-2.5 py-1 text-[11px] font-semibold text-slate-700 transition-colors hover:bg-slate-50"
                      >
                        {isZh ? '去数据报表' : 'View Report'}
                        <ArrowRight className="h-3 w-3" />
                      </button>
                    </div>
                  ))}
                </div>
              </div>
            )}
          </div>
        );
      })}
      <div ref={endRef} />
    </div>
  );
}
