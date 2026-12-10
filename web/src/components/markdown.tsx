import type { ReactNode } from 'react'
import { cn } from '@/lib/utils'

// MarkdownText renders the small Markdown subset that announcement bodies use:
// headings, paragraphs, lists, quotes, fenced code, rules and inline emphasis.
// It builds React nodes instead of HTML, so raw HTML in a notice is shown as
// text and never executed.
export function MarkdownText(props: { content: string; className?: string }) {
  return (
    <div className={cn('space-y-2 break-words text-sm leading-6', props.className)}>
      {renderBlocks(props.content)}
    </div>
  )
}

const fencePattern = /^\s*```/
const headingPattern = /^(#{1,6})\s+(.*)$/
const rulePattern = /^\s*(-{3,}|\*{3,}|_{3,})\s*$/
const quotePattern = /^\s*>\s?/
const unorderedPattern = /^\s*[-*+]\s+/
const orderedPattern = /^\s*\d+[.)]\s+/

function isBlockStart(line: string) {
  const trimmed = line.trim()
  if (!trimmed) return true
  return fencePattern.test(line) || headingPattern.test(trimmed) || rulePattern.test(line) ||
    quotePattern.test(line) || unorderedPattern.test(line) || orderedPattern.test(line)
}

function renderBlocks(content: string): ReactNode[] {
  const lines = content.replace(/\r\n/g, '\n').split('\n')
  const blocks: ReactNode[] = []
  let index = 0
  let key = 0
  const nextKey = () => `block-${key++}`

  while (index < lines.length) {
    const line = lines[index]
    if (!line.trim()) {
      index += 1
      continue
    }

    if (fencePattern.test(line)) {
      const code: string[] = []
      index += 1
      while (index < lines.length && !fencePattern.test(lines[index])) {
        code.push(lines[index])
        index += 1
      }
      index += 1
      blocks.push(
        <pre key={nextKey()} className="overflow-x-auto rounded-lg bg-slate-950 p-3 text-xs leading-5 text-slate-100">
          <code>{code.join('\n')}</code>
        </pre>,
      )
      continue
    }

    const heading = headingPattern.exec(line.trim())
    if (heading) {
      const level = heading[1].length
      const sizes = ['text-xl', 'text-lg', 'text-base', 'text-sm', 'text-sm', 'text-sm']
      const Tag = `h${level}` as 'h1' | 'h2' | 'h3' | 'h4' | 'h5' | 'h6'
      blocks.push(
        <Tag key={nextKey()} className={cn('font-semibold', sizes[level - 1])}>
          {renderInline(heading[2])}
        </Tag>,
      )
      index += 1
      continue
    }

    if (rulePattern.test(line)) {
      blocks.push(<hr key={nextKey()} className="border-border" />)
      index += 1
      continue
    }

    if (quotePattern.test(line)) {
      const quote: string[] = []
      while (index < lines.length && quotePattern.test(lines[index])) {
        quote.push(lines[index].replace(quotePattern, ''))
        index += 1
      }
      blocks.push(
        <blockquote key={nextKey()} className="border-l-2 border-primary/40 pl-3 text-muted-foreground">
          {renderMultiline(quote)}
        </blockquote>,
      )
      continue
    }

    if (unorderedPattern.test(line)) {
      const items: string[] = []
      while (index < lines.length && unorderedPattern.test(lines[index])) {
        items.push(lines[index].replace(unorderedPattern, ''))
        index += 1
      }
      blocks.push(
        <ul key={nextKey()} className="list-disc space-y-1 pl-5">
          {items.map((item, itemIndex) => <li key={itemIndex}>{renderInline(item)}</li>)}
        </ul>,
      )
      continue
    }

    if (orderedPattern.test(line)) {
      const items: string[] = []
      while (index < lines.length && orderedPattern.test(lines[index])) {
        items.push(lines[index].replace(orderedPattern, ''))
        index += 1
      }
      blocks.push(
        <ol key={nextKey()} className="list-decimal space-y-1 pl-5">
          {items.map((item, itemIndex) => <li key={itemIndex}>{renderInline(item)}</li>)}
        </ol>,
      )
      continue
    }

    const paragraph: string[] = []
    while (index < lines.length && !isBlockStart(lines[index])) {
      paragraph.push(lines[index])
      index += 1
    }
    blocks.push(<p key={nextKey()}>{renderMultiline(paragraph)}</p>)
  }

  return blocks
}

function renderMultiline(lines: string[]) {
  return lines.map((line, index) => (
    <span key={index}>
      {index > 0 ? <br /> : null}
      {renderInline(line)}
    </span>
  ))
}

const inlinePattern = /(`[^`]+`|\*\*[^*]+\*\*|__[^_]+__|~~[^~]+~~|\*[^*\s][^*]*\*|_[^_\s][^_]*_|\[[^\]]+\]\([^)\s]+\))/g

function renderInline(text: string): ReactNode[] {
  const nodes: ReactNode[] = []
  let lastIndex = 0
  for (const match of text.matchAll(inlinePattern)) {
    const token = match[0]
    const start = match.index ?? 0
    if (start > lastIndex) {
      nodes.push(text.slice(lastIndex, start))
    }
    nodes.push(renderToken(token, nodes.length))
    lastIndex = start + token.length
  }
  if (lastIndex < text.length) {
    nodes.push(text.slice(lastIndex))
  }
  return nodes
}

function renderToken(token: string, key: number): ReactNode {
  if (token.startsWith('`') && token.endsWith('`')) {
    return <code key={key} className="rounded bg-muted px-1 py-0.5 font-mono text-[0.85em]">{token.slice(1, -1)}</code>
  }
  if ((token.startsWith('**') && token.endsWith('**')) || (token.startsWith('__') && token.endsWith('__'))) {
    return <strong key={key}>{token.slice(2, -2)}</strong>
  }
  if (token.startsWith('~~') && token.endsWith('~~')) {
    return <del key={key}>{token.slice(2, -2)}</del>
  }
  if ((token.startsWith('*') && token.endsWith('*')) || (token.startsWith('_') && token.endsWith('_'))) {
    return <em key={key}>{token.slice(1, -1)}</em>
  }
  const link = /^\[([^\]]+)\]\(([^)\s]+)\)$/.exec(token)
  if (link) {
    const href = safeHref(link[2])
    if (href) {
      return <a key={key} href={href} target="_blank" rel="noreferrer" className="font-medium text-primary hover:underline">{link[1]}</a>
    }
    return <span key={key}>{link[1]}</span>
  }
  return <span key={key}>{token}</span>
}

function safeHref(value: string) {
  const url = value.trim()
  if (/^(https?:|mailto:)/i.test(url) || url.startsWith('/') || url.startsWith('#')) {
    return url
  }
  return null
}
