import { Radio, RadioGroup, Select } from '@douyinfe/semi-ui-19'
import { useQuery } from '@tanstack/react-query'
import { useEffect, useRef, useState } from 'react'
import { useT } from '../../i18n'
import { api } from '../../lib/api'
import { formatDuration } from '../../lib/duration'
import { errorText, formatTime } from '../../lib/hooks'
import type { Backlog, Sprint } from './types'

interface Point { at: string; remaining: number; open: number }
interface Data { sprint: Sprint; completedAt: string | null; points: Point[] }

const height = 280
const pad = { left: 56, right: 16, top: 12, bottom: 28 }

/** 階梯線：數值在事件發生時改變，之後維持到下一個事件。虛線為理想進度。 */
function Chart({ data, value, label }: { data: Data; value: (p: Point) => number; label: (v: number) => string }) {
  const { t } = useT()
  const box = useRef<HTMLDivElement>(null)
  const [width, setWidth] = useState(720)
  const [hover, setHover] = useState<number>()
  useEffect(() => {
    const observer = new ResizeObserver(([e]) => setWidth(e.contentRect.width))
    observer.observe(box.current!)
    return () => observer.disconnect()
  }, [])
  const times = data.points.map((p) => Date.parse(p.at))
  const start = times[0]
  const last = data.completedAt ? Date.parse(data.completedAt) : Math.max(Date.now(), times[times.length - 1])
  const planned = data.sprint.endAt ? Date.parse(data.sprint.endAt) : last
  const end = Math.max(planned, last, start + 1)
  const top = Math.max(1, ...data.points.map(value))
  const x = (at: number) => pad.left + ((at - start) / (end - start)) * (width - pad.left - pad.right)
  const y = (v: number) => pad.top + (1 - v / top) * (height - pad.top - pad.bottom)
  const path = data.points.map((p, i) => (i ? `H${x(times[i])}V${y(value(p))}` : `M${x(times[0])},${y(value(p))}`)).join('') + `H${x(last)}`
  const at = hover === undefined ? undefined : Math.min(Math.max(hover, start), last)
  const current = at === undefined ? undefined : data.points[Math.max(0, times.findLastIndex((v) => v <= at))]
  const day = (ms: number) => new Date(ms).toLocaleDateString(undefined, { month: 'numeric', day: 'numeric' })
  return (
    <div ref={box} className="burndown">
      <div className="row burndown-legend">
        <span><i className="swatch" />{t('burndown.actual')}</span>
        <span><i className="swatch guide" />{t('burndown.ideal')}</span>
      </div>
      <svg width={width} height={height} role="img" aria-label={t('burndown.title')}
        onPointerMove={(e) => setHover(start + ((e.clientX - e.currentTarget.getBoundingClientRect().left - pad.left) / (width - pad.left - pad.right)) * (end - start))}
        onPointerLeave={() => setHover(undefined)}>
        {[0, 0.5, 1].map((f) => (
          <g key={f}>
            <line className="grid-line" x1={pad.left} x2={width - pad.right} y1={y(top * f)} y2={y(top * f)} />
            <text x={pad.left - 8} y={y(top * f) + 4} textAnchor="end">{label(Math.round(top * f))}</text>
          </g>
        ))}
        {[0, 0.5, 1].map((f) => (
          <text key={f} x={x(start + (end - start) * f)} y={height - 8} textAnchor={f === 0 ? 'start' : f === 1 ? 'end' : 'middle'}>{day(start + (end - start) * f)}</text>
        ))}
        <line className="guide" x1={x(start)} y1={y(value(data.points[0]))} x2={x(planned)} y2={y(0)} />
        <path className="series" d={path} />
        {current && (
          <>
            <line className="crosshair" x1={x(at!)} x2={x(at!)} y1={pad.top} y2={height - pad.bottom} />
            <circle className="marker" cx={x(at!)} cy={y(value(current))} r={4} />
          </>
        )}
      </svg>
      {current && (
        <div className="chart-tip" style={{ left: Math.min(x(at!) + 8, width - 190) }}>
          <strong>{label(value(current))}</strong>
          <div className="muted">{formatTime(new Date(at!).toISOString())}</div>
        </div>
      )}
    </div>
  )
}

export function BurndownView({ id }: { id: string }) {
  const { t } = useT()
  const sprints = useQuery({ queryKey: ['board', id, 'backlog'], queryFn: () => api<Backlog>(`/boards/${id}/backlog`), staleTime: 0 })
  const choices = [...(sprints.data?.sprints.map((s) => s.sprint).filter((s) => s.state === 'active') ?? []), ...[...(sprints.data?.closed ?? [])].reverse()]
  const [picked, setPicked] = useState<number>()
  const [unit, setUnit] = useState<'remaining' | 'open'>()
  const sprint = picked ?? choices[0]?.id
  const data = useQuery({ queryKey: ['board', id, 'burndown', sprint], queryFn: () => api<Data>(`/sprints/${sprint}/burndown`), enabled: !!sprint, staleTime: 0 })
  if (sprints.data && !sprint) return <p className="muted">{t('burndown.none')}</p>
  if (data.error) return <p role="alert">{errorText(data.error)}</p>
  if (!data.data?.points.length) return <p>{t('common.loading')}</p>
  // 沒有任何估計時改看張數
  const measure = unit ?? (data.data.points.some((p) => p.remaining > 0) ? 'remaining' : 'open')
  const value = (p: Point) => p[measure]
  const label = (v: number) => (measure === 'open' ? String(v) : v ? formatDuration(v) : '0')
  return (
    <div className="card">
      <div className="row" style={{ justifyContent: 'space-between' }}>
        <Select aria-label="Sprint" style={{ width: 240 }} value={sprint} onChange={(v) => setPicked(v as number)} optionList={choices.map((s) => ({ value: s.id, label: s.name }))} />
        <RadioGroup type="button" value={measure} onChange={(e) => setUnit(e.target.value)}>
          <Radio value="remaining">{t('burndown.time')}</Radio>
          <Radio value="open">{t('burndown.count')}</Radio>
        </RadioGroup>
      </div>
      <Chart data={data.data} value={value} label={label} />
      <details>
        <summary>{t('burndown.table')}</summary>
        <table className="grid">
          <thead><tr><th>{t('burndown.at')}</th><th>{t('burndown.time')}</th><th>{t('burndown.count')}</th></tr></thead>
          <tbody>
            {data.data.points.map((p) => <tr key={p.at}><td>{formatTime(p.at)}</td><td>{p.remaining ? formatDuration(p.remaining) : '0'}</td><td>{p.open}</td></tr>)}
          </tbody>
        </table>
      </details>
    </div>
  )
}
