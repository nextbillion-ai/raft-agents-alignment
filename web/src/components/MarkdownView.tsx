import React from 'react';

export function formatCheckinPreview(content: string): string {
  return content
    .replace(/\r\n/g, '\n')
    .split('\n')
    .map((raw) => {
      let line = raw.trim();
      if (!line) return '';
      line = line.replace(/^#{1,6}\s+/, '');
      line = line.replace(/^[-*]\s+/, '• ');
      line = line.replace(/\[([^\]]+)\]\([^)]+\)/g, '$1');
      line = line.replace(/\*\*([^*]+)\*\*/g, '$1');
      line = line.replace(/__([^_]+)__/g, '$1');
      line = line.replace(/`([^`]+)`/g, '$1');
      return line;
    })
    .filter(Boolean)
    .join('\n');
}

function renderInline(text: string): React.ReactNode[] {
  const parts: React.ReactNode[] = [];
  const regex = /(`[^`]+`|\*\*[^*]+\*\*)/g;
  let lastIndex = 0;
  let match: RegExpExecArray | null;
  let key = 0;

  while ((match = regex.exec(text)) !== null) {
    if (match.index > lastIndex) {
      parts.push(text.slice(lastIndex, match.index));
    }
    const token = match[0];
    if (token.startsWith('`') && token.endsWith('`')) {
      parts.push(
        <code
          key={key++}
          className="rounded-xs bg-fill-muted px-1 py-0.5 font-mono text-[12px] text-foreground"
        >
          {token.slice(1, -1)}
        </code>,
      );
    } else if (token.startsWith('**') && token.endsWith('**')) {
      parts.push(
        <strong key={key++} className="font-semibold text-foreground">
          {token.slice(2, -2)}
        </strong>,
      );
    }
    lastIndex = regex.lastIndex;
  }
  if (lastIndex < text.length) {
    parts.push(text.slice(lastIndex));
  }
  return parts;
}

export function MarkdownView({ content, className }: { content: string; className?: string }) {
  const lines = content.replace(/\r\n/g, '\n').split('\n');
  const blocks: React.ReactNode[] = [];
  let listItems: string[] = [];
  let key = 0;

  const flushList = () => {
    if (listItems.length === 0) return;
    blocks.push(
      <ul key={key++} className="list-disc space-y-1 pl-5 text-sm leading-relaxed text-foreground">
        {listItems.map((item, idx) => (
          <li key={idx}>{renderInline(item)}</li>
        ))}
      </ul>,
    );
    listItems = [];
  };

  for (const rawLine of lines) {
    const line = rawLine.trim();
    if (!line) {
      flushList();
      continue;
    }
    if (line.startsWith('- ') || line.startsWith('* ') || /^\d+\.\s+/.test(line)) {
      listItems.push(line.replace(/^(-|\*|\d+\.)\s+/, ''));
      continue;
    }
    flushList();
    if (line.startsWith('### ')) {
      blocks.push(
        <h4 key={key++} className="pt-1 text-sm font-semibold text-foreground">
          {renderInline(line.slice(4))}
        </h4>,
      );
    } else if (line.startsWith('## ')) {
      blocks.push(
        <h3 key={key++} className="pt-1 text-base font-semibold text-foreground">
          {renderInline(line.slice(3))}
        </h3>,
      );
    } else if (line.startsWith('# ')) {
      blocks.push(
        <h3 key={key++} className="pt-1 text-base font-bold text-foreground">
          {renderInline(line.slice(2))}
        </h3>,
      );
    } else {
      blocks.push(
        <p key={key++} className="text-sm leading-relaxed text-foreground">
          {renderInline(line)}
        </p>,
      );
    }
  }
  flushList();

  return <div className={className ?? 'space-y-2'}>{blocks}</div>;
}
