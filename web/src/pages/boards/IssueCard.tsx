import { Tag } from '@douyinfe/semi-ui-19'
import { Link } from '@tanstack/react-router'
import { formatDuration } from '../../lib/duration'
import type { Card } from './types'

export function IssueCard({ card }: { card: Card }) {
  return (
    <>
      <div className="card-summary">{card.summary}</div>
      <div className="row card-meta">
        <Link to="/browse/$key" params={{ key: card.key }}>{card.key}</Link>
        <Tag>{card.typeName}</Tag>
        {card.priorityName && <span className="muted">{card.priorityName}</span>}
        {card.remainingEstimate != null && <span className="muted">{formatDuration(card.remainingEstimate)}</span>}
        <span className="muted" style={{ marginLeft: 'auto' }}>{card.assigneeName}</span>
      </div>
    </>
  )
}
