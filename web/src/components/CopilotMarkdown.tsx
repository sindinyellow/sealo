import React, { useState } from 'react';
import { Check, Copy } from 'lucide-react';
import { toast } from './ui/Toast';

/**
 * Strips common Markdown markers so text can be cleanly inserted into the chat composer or copied as plain text.
 */
export function stripMarkdownPlain(md: string): string {
  return md
    .replace(/\r\n/g, '\n')
    .replace(/```[^\n]*\n([\s\S]*?)```/g, '$1')
    .replace(/^#{1,6}\s+/gm, '')
    .replace(/^>\s?/gm, '')
    .replace(/\*\*(.+?)\*\*/g, '$1')
    .replace(/__(.+?)__/g, '$1')
    .replace(/`([^`]+)`/g, '$1')
    .replace(/^\s*[-*•]\s+/gm, '• ')
    .replace(/\n{3,}/g, '\n\n')
    .trim();
}

function renderInline(text: string, keyPrefix: string): React.ReactNode[] {
  const nodes: React.ReactNode[] = [];
  const tokenRegex = /(\*\*[^*\n]+?\*\*|`[^`\n]+?`)/g;
  let lastIndex = 0;
  let match: RegExpExecArray | null;
  let idx = 0;

  while ((match = tokenRegex.exec(text)) !== null) {
    if (match.index > lastIndex) {
      nodes.push(text.slice(lastIndex, match.index));
    }
    const token = match[0];
    if (token.startsWith('**') && token.endsWith('**')) {
      const inner = token.slice(2, -2);
      nodes.push(
        <strong
          key={`${keyPrefix}-b-${idx++}`}
          className="font-semibold text-[#0F172A] dark:text-white"
        >
          {inner}
        </strong>
      );
    } else if (token.startsWith('`') && token.endsWith('`')) {
      const inner = token.slice(1, -1);
      nodes.push(
        <code
          key={`${keyPrefix}-c-${idx++}`}
          className="px-1.5 py-0.5 mx-0.5 rounded bg-[#F1F5F9] dark:bg-[#0D121D] border border-[#E2E8F0] dark:border-[#243045] font-mono text-[11.5px] text-[#1D4ED8] dark:text-[#93C5FD]"
        >
          {inner}
        </code>
      );
    }
    lastIndex = match.index + token.length;
  }

  if (lastIndex < text.length) {
    nodes.push(text.slice(lastIndex));
  }
  return nodes;
}

const CodeBlockView: React.FC<{ lang: string; code: string }> = ({ lang, code }) => {
  const [copied, setCopied] = useState(false);

  const handleCopy = async () => {
    try {
      await navigator.clipboard.writeText(code);
      setCopied(true);
      toast.success('已复制代码块内容');
      window.setTimeout(() => setCopied(false), 1500);
    } catch {
      toast.error('复制失败，请检查剪贴板权限');
    }
  };

  return (
    <div className="my-2 rounded-lg border border-[#E2E8F0] dark:border-[#243045] bg-[#F8FAFC] dark:bg-[#0B0F19] overflow-hidden">
      <div className="px-2.5 py-1 border-b border-[#E2E8F0] dark:border-[#243045] flex items-center justify-between text-[10.5px] text-[#64748B] dark:text-[#94A3B8]">
        <span className="font-mono uppercase">{lang || 'text'}</span>
        <button
          type="button"
          onClick={handleCopy}
          className="inline-flex items-center gap-1 hover:text-[#2563EB] dark:hover:text-[#60A5FA] transition-colors"
        >
          {copied ? <Check className="w-3 h-3 text-emerald-500" /> : <Copy className="w-3 h-3" />}
          <span>{copied ? '已复制' : '复制'}</span>
        </button>
      </div>
      <pre className="p-2.5 text-[11.5px] font-mono leading-relaxed text-[#0F172A] dark:text-[#E2E8F0] overflow-x-auto whitespace-pre-wrap break-words">
        {code}
      </pre>
    </div>
  );
};

function isTableSeparatorLine(line: string): boolean {
  const trimmed = line.trim();
  if (!trimmed.includes('|') || !trimmed.includes('-')) return false;
  return /^\|?(\s*:?-+:?\s*\|)+\s*:?-+:?\s*\|?$/.test(trimmed);
}

function parseTableRow(line: string): string[] {
  let trimmed = line.trim();
  if (trimmed.startsWith('|')) trimmed = trimmed.slice(1);
  if (trimmed.endsWith('|')) trimmed = trimmed.slice(0, -1);
  return trimmed.split('|').map((cell) => cell.trim());
}

export const CopilotMarkdown: React.FC<{ content: string }> = ({ content }) => {
  const lines = content.replace(/\r\n/g, '\n').split('\n');
  const blocks: React.ReactNode[] = [];
  let i = 0;

  while (i < lines.length) {
    const line = lines[i];
    const trimmed = line.trim();

    if (trimmed === '') {
      i++;
      continue;
    }

    // Fenced code block
    if (trimmed.startsWith('```')) {
      const lang = trimmed.slice(3).trim();
      const codeLines: string[] = [];
      i++;
      while (i < lines.length && !lines[i].trim().startsWith('```')) {
        codeLines.push(lines[i]);
        i++;
      }
      if (i < lines.length) i++;
      blocks.push(<CodeBlockView key={`blk-${blocks.length}`} lang={lang} code={codeLines.join('\n')} />);
      continue;
    }

    // Horizontal rule
    if (/^(-{3,}|\*{3,})$/.test(trimmed)) {
      blocks.push(
        <hr
          key={`blk-${blocks.length}`}
          className="my-2 border-t border-[#E2E8F0] dark:border-[#243045]"
        />
      );
      i++;
      continue;
    }

    // Headings (# .. ####)
    const headingMatch = trimmed.match(/^(#{1,4})\s+(.+)$/);
    if (headingMatch) {
      const level = headingMatch[1].length;
      const text = headingMatch[2].trim();
      if (level <= 2) {
        blocks.push(
          <div
            key={`blk-${blocks.length}`}
            className="mt-2.5 mb-1.5 pb-1 border-b border-[#E2E8F0]/80 dark:border-[#243045] flex items-center gap-1.5 text-[13px] font-semibold text-[#0F172A] dark:text-white"
          >
            <span className="w-1 h-3.5 rounded-full bg-[#2563EB] shrink-0" />
            <span>{renderInline(text, `h-${blocks.length}`)}</span>
          </div>
        );
      } else {
        blocks.push(
          <div
            key={`blk-${blocks.length}`}
            className="mt-2 mb-1 text-[12.5px] font-semibold text-[#1E293B] dark:text-[#F1F5F9]"
          >
            {renderInline(text, `h-${blocks.length}`)}
          </div>
        );
      }
      i++;
      continue;
    }

    // Markdown table
    if (
      trimmed.includes('|') &&
      i + 1 < lines.length &&
      isTableSeparatorLine(lines[i + 1])
    ) {
      const headers = parseTableRow(trimmed);
      i += 2;
      const rows: string[][] = [];
      while (i < lines.length && lines[i].trim().includes('|') && lines[i].trim() !== '') {
        rows.push(parseTableRow(lines[i]));
        i++;
      }
      blocks.push(
        <div
          key={`blk-${blocks.length}`}
          className="my-2 overflow-x-auto rounded-lg border border-[#E2E8F0] dark:border-[#243045]"
        >
          <table className="w-full text-left border-collapse text-[11.5px]">
            <thead>
              <tr className="bg-[#F8FAFC] dark:bg-[#0D121D] border-b border-[#E2E8F0] dark:border-[#243045]">
                {headers.map((h, hIdx) => (
                  <th
                    key={hIdx}
                    className="px-2.5 py-1.5 font-semibold text-[#334155] dark:text-[#CBD5E1] whitespace-nowrap"
                  >
                    {renderInline(h, `th-${blocks.length}-${hIdx}`)}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody className="divide-y divide-[#E2E8F0]/70 dark:divide-[#243045]">
              {rows.map((r, rIdx) => (
                <tr key={rIdx} className="bg-white dark:bg-[#161E2E]">
                  {headers.map((_, cIdx) => (
                    <td
                      key={cIdx}
                      className="px-2.5 py-1.5 text-[#334155] dark:text-[#CBD5E1]"
                    >
                      {renderInline(r[cIdx] || '', `td-${blocks.length}-${rIdx}-${cIdx}`)}
                    </td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      );
      continue;
    }

    // Blockquote
    if (trimmed.startsWith('>')) {
      const quoteLines: string[] = [];
      while (i < lines.length && lines[i].trim().startsWith('>')) {
        quoteLines.push(lines[i].trim().replace(/^>\s?/, ''));
        i++;
      }
      blocks.push(
        <blockquote
          key={`blk-${blocks.length}`}
          className="my-1.5 pl-2.5 border-l-2 border-[#2563EB]/70 text-[12px] text-[#475569] dark:text-[#94A3B8] space-y-1"
        >
          {quoteLines.map((ql, qIdx) => (
            <div key={qIdx}>{renderInline(ql, `q-${blocks.length}-${qIdx}`)}</div>
          ))}
        </blockquote>
      );
      continue;
    }

    // Unordered list
    if (/^\s*[-*•]\s+/.test(line)) {
      const items: { nested: boolean; text: string }[] = [];
      while (i < lines.length && /^\s*[-*•]\s+/.test(lines[i])) {
        const rawLine = lines[i];
        const leadingSpaces = rawLine.length - rawLine.trimStart().length;
        items.push({
          nested: leadingSpaces >= 2,
          text: rawLine.trim().replace(/^[-*•]\s+/, ''),
        });
        i++;
      }
      blocks.push(
        <ul key={`blk-${blocks.length}`} className="my-1 space-y-1">
          {items.map((it, liIdx) => (
            <li
              key={liIdx}
              className={`flex items-start gap-1.5 text-[12.5px] leading-relaxed text-[#334155] dark:text-[#CBD5E1] ${
                it.nested ? 'pl-3.5' : ''
              }`}
            >
              <span
                className={`mt-[7px] w-1.5 h-1.5 rounded-full shrink-0 ${
                  it.nested
                    ? 'border border-[#64748B] bg-transparent'
                    : 'bg-[#2563EB]/75 dark:bg-[#60A5FA]/80'
                }`}
              />
              <span className="flex-1 min-w-0">
                {renderInline(it.text, `ul-${blocks.length}-${liIdx}`)}
              </span>
            </li>
          ))}
        </ul>
      );
      continue;
    }

    // Ordered list
    if (/^\s*\d+[.)]\s+/.test(line)) {
      const items: { num: string; text: string }[] = [];
      while (i < lines.length && /^\s*\d+[.)]\s+/.test(lines[i])) {
        const m = lines[i].trim().match(/^(\d+)[.)]\s+(.+)$/);
        if (m) {
          items.push({ num: m[1], text: m[2] });
        }
        i++;
      }
      blocks.push(
        <ol key={`blk-${blocks.length}`} className="my-1 space-y-1">
          {items.map((it, liIdx) => (
            <li
              key={liIdx}
              className="flex items-start gap-1.5 text-[12.5px] leading-relaxed text-[#334155] dark:text-[#CBD5E1]"
            >
              <span className="font-mono text-[11px] font-semibold text-[#2563EB] dark:text-[#60A5FA] mt-[2px] shrink-0">
                {it.num}.
              </span>
              <span className="flex-1 min-w-0">
                {renderInline(it.text, `ol-${blocks.length}-${liIdx}`)}
              </span>
            </li>
          ))}
        </ol>
      );
      continue;
    }

    // Regular paragraph (merge consecutive plain lines)
    const paraLines: string[] = [];
    while (
      i < lines.length &&
      lines[i].trim() !== '' &&
      !lines[i].trim().startsWith('```') &&
      !/^(#{1,4})\s+/.test(lines[i].trim()) &&
      !/^(-{3,}|\*{3,})$/.test(lines[i].trim()) &&
      !lines[i].trim().startsWith('>') &&
      !/^\s*[-*•]\s+/.test(lines[i]) &&
      !/^\s*\d+[.)]\s+/.test(lines[i]) &&
      !(
        lines[i].trim().includes('|') &&
        i + 1 < lines.length &&
        isTableSeparatorLine(lines[i + 1])
      )
    ) {
      paraLines.push(lines[i].trim());
      i++;
    }
    blocks.push(
      <p
        key={`blk-${blocks.length}`}
        className="text-[12.5px] leading-relaxed text-[#1E293B] dark:text-[#E2E8F0] my-1"
      >
        {paraLines.map((pl, pIdx) => (
          <React.Fragment key={pIdx}>
            {pIdx > 0 && <br />}
            {renderInline(pl, `p-${blocks.length}-${pIdx}`)}
          </React.Fragment>
        ))}
      </p>
    );
  }

  return <div className="space-y-0.5 break-words">{blocks}</div>;
};
