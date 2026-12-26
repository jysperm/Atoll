import { cx } from '../lib/format'
import { useContentLinks } from '../lib/side'

// Summary is what a person, a group or a collection says about itself.
export function Summary({ of, className }: { of: { summary?: string; summary_html?: string }; className?: string }) {
  const onClick = useContentLinks()
  if (of.summary_html) {
    return <div className={cx('content text-[15px]', className)} onClick={onClick} dangerouslySetInnerHTML={{ __html: of.summary_html }} />
  }
  return of.summary ? <p className={cx('whitespace-pre-wrap text-[15px]', className)}>{of.summary}</p> : null
}
