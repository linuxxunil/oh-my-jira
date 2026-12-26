import { Banner, Button, Dropdown } from '@douyinfe/semi-ui-19'
import { keepPreviousData, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate, useParams } from '@tanstack/react-router'
import { useMemo, useState, type KeyboardEvent } from 'react'
import { CreateIssueModal } from '../../components/CreateIssueModal'
import { VirtualTree, type DropZone } from '../../components/VirtualTree'
import { useT } from '../../i18n'
import { api } from '../../lib/api'
import { errorText, showError, useLookups, useMe } from '../../lib/hooks'
import { keyMove, visibleRows, type KeyMove } from '../../lib/tree'
import type { StructureInfo } from '../Structures'
import { columnTitle, renderColumn, summaryCell, type Save } from './columns'
import { AddIssueDialog, ColumnsDialog, FolderDialog, GeneratorDialog, GeneratorList, HistoryDialog, SettingsDialog } from './dialogs'
import type { Column, Config, Forest, Generator, GeneratorKind, Row } from './types'

type Dialog = 'issue' | 'create' | 'folder' | 'columns' | 'settings' | 'history' | { generator: GeneratorKind; existing?: Generator } | { rename: Row } | null

const defaultColumns: Column[] = [{ key: 'key' }, { key: 'status' }, { key: 'assigneeId' }, { key: 'sumRemaining' }, { key: 'progress' }]

function stored<T>(key: string, fallback: T): T {
  try {
    return (JSON.parse(localStorage.getItem(key) ?? 'null') as T) ?? fallback
  } catch {
    return fallback
  }
}

export default function StructureView() {
  const { t } = useT()
  const { id } = useParams({ strict: false }) as { id: string }
  const navigate = useNavigate()
  const queries = useQueryClient()
  const me = useMe().data
  const lookups = useLookups().data
  const query = useQuery({
    queryKey: ['structure', id],
    queryFn: () => api<{ structure: StructureInfo; forest: Forest }>(`/structures/${id}`),
    placeholderData: keepPreviousData,
    refetchInterval: 15_000,
  })
  const [dialog, setDialog] = useState<Dialog>(null)
  const [selected, setSelected] = useState<string | null>(null)
  const [collapsed, setCollapsed] = useState(() => new Set<string>(stored<string[]>(`ohj.collapsed.${id}`, [])))
  const [columns, setColumnsState] = useState<Column[]>(() => stored('ohj.columns', defaultColumns))
  const setColumns = (c: Column[]) => { setColumnsState(c); localStorage.setItem('ohj.columns', JSON.stringify(c)) }

  const forest = query.data?.forest
  const rows = useMemo(() => visibleRows(forest?.rows ?? [], collapsed), [forest, collapsed])
  const current = forest?.rows.find((r) => r.id === selected)
  const canEdit = query.data && ['edit', 'admin'].includes(query.data.structure.level)

  const run = async (fn: () => Promise<unknown>) => {
    try {
      await fn()
      return true
    } catch (e) {
      showError(e)
      return false
    } finally {
      await queries.invalidateQueries({ queryKey: ['structure', id] })
    }
  }
  const move = (rowId: string, targetId: string, zone: DropZone) => run(() => api(`/structures/${id}/move`, { body: { rowId, targetId, zone } }))
  const save: Save = (issue, field, before, after) => run(() => api(`/issues/${issue.key}`, { method: 'PATCH', body: { changes: { [field]: after }, original: { [field]: before } } }))

  /** 新節點放哪裡：選取資料夾時放裡面，否則放在選取節點的同層之後。 */
  const place = () => {
    if (!current || current.nodeId === null) return {}
    if (current.kind === 'folder') return { parentId: current.nodeId }
    const parent = forest!.rows.find((r) => r.id === current.parentId)
    return { parentId: parent?.nodeId ?? null, afterId: current.nodeId }
  }
  const addNode = (body: object) => run(() => api(`/structures/${id}/nodes`, { body }))
  const removeNode = (node: number) => run(() => api(`/structures/${id}/nodes/${node}`, { method: 'DELETE' }))

  const keyboard = (e: KeyboardEvent, row: Row) => {
    const moves: Record<string, KeyMove> = { ArrowUp: 'up', ArrowDown: 'down', ArrowRight: 'indent', ArrowLeft: 'outdent' }
    if (e.altKey && moves[e.key]) {
      e.preventDefault()
      const to = canEdit && keyMove(forest!.rows, row.id, moves[e.key])
      if (to) move(row.id, to.targetId, to.zone)
    } else if (e.key === 'Enter' && row.issue) {
      navigate({ to: '/browse/$key', params: { key: row.issue.key } })
    } else if (e.key === 'Delete' && canEdit && row.nodeId !== null) {
      removeNode(row.nodeId)
    }
  }

  if (query.error) return <Banner type="warning" closeIcon={null} description={errorText(query.error)} />
  if (!query.data || !forest || !me) return <p>{t('common.loading')}</p>
  const structure = query.data.structure
  const nameOf = (node: number | null) => {
    const row = node === null ? undefined : forest.rows.find((r) => r.nodeId === node)
    return row ? (row.issue?.key ?? row.title) : t('structure.root')
  }
  // 產生器掛在選取的手動節點下；沒有選取時作用於整棵樹
  const scope = current && current.kind !== 'group' ? current.nodeId : null
  const collapse = (next: Set<string>) => { setCollapsed(next); localStorage.setItem(`ohj.collapsed.${id}`, JSON.stringify([...next])) }

  return (
    <div className="stack">
      <div className="row" style={{ justifyContent: 'space-between' }}>
        <h2 style={{ margin: 0 }}>{structure.name}</h2>
        <div className="row">
          <Button onClick={() => setDialog('columns')}>{t('structure.columns')}</Button>
          <Button onClick={() => setDialog('history')}>{t('structure.history')}</Button>
          {structure.level === 'admin' && <Button onClick={() => setDialog('settings')}>{t('structure.settings')}</Button>}
        </div>
      </div>
      {canEdit && (
        <div className="row">
          <Button theme="solid" onClick={() => setDialog('issue')}>{t('structure.addIssue')}</Button>
          <Button onClick={() => setDialog('create')}>{t('structure.newIssue')}</Button>
          <Button onClick={() => setDialog('folder')}>{t('structure.folder')}</Button>
          <Dropdown trigger="click" clickToHide render={(
            <Dropdown.Menu>
              {(['insert', 'extend', 'group', 'sort', 'filter'] as GeneratorKind[]).map((k) => (
                <Dropdown.Item key={k} onClick={() => setDialog({ generator: k })}>{t(`generator.${k}`)}</Dropdown.Item>
              ))}
            </Dropdown.Menu>
          )}>
            <Button>{t('structure.addGenerator')}</Button>
          </Dropdown>
          {current?.kind === 'folder' && <Button onClick={() => setDialog({ rename: current })}>{t('structure.rename')}</Button>}
          <Button disabled={current?.nodeId == null} onClick={() => removeNode(current!.nodeId!)}>{t('structure.removeRow')}</Button>
          <Button onClick={() => run(() => api(`/structures/${id}/undo`, { method: 'POST' }))}>{t('structure.undo')}</Button>
        </div>
      )}
      <GeneratorList generators={forest.generators} nameOf={nameOf}
        onEdit={(g) => canEdit && setDialog({ generator: g.kind, existing: g })}
        onRemove={(g) => removeNode(g.id)} />
      {forest.warnings.map((w) => <Banner key={w.nodeId + w.code} type="warning" closeIcon={null} description={t(`error.${w.code}` as 'error.search_unavailable', { detail: w.detail })} />)}
      {forest.truncated && <Banner type="warning" closeIcon={null} description={t('structure.truncated')} />}
      <div className="card" style={{ padding: 8, overflowX: 'auto' }}>
        <p className="muted" data-testid="row-count">{t('structure.rowCount', { count: forest.rows.length })}</p>
        <VirtualTree
          rows={rows}
          height={Math.max(360, window.innerHeight - 340)}
          selected={selected}
          onSelect={setSelected}
          onToggle={(row) => collapse(new Set(collapsed.has(row) ? [...collapsed].filter((x) => x !== row) : [...collapsed, row]))}
          onDrop={canEdit ? move : undefined}
          onKey={keyboard}
          columns={[
            { key: 'summary', title: columnTitle({ key: 'summary' }), width: 420, render: (r) => summaryCell(r, save) },
            ...columns.map((c) => renderColumn(c, lookups, save)),
          ]}
        />
        <p className="muted">{t('structure.keys')}</p>
      </div>
      {dialog === 'issue' && <AddIssueDialog onClose={() => setDialog(null)} onAdd={(issueKey) => addNode({ kind: 'issue', issueKey, ...place() })} />}
      {dialog === 'create' && <CreateIssueModal onClose={() => setDialog(null)} onCreated={(issue) => { addNode({ kind: 'issue', issueKey: issue.key, ...place() }) }} />}
      {dialog === 'folder' && <FolderDialog initial="" onClose={() => setDialog(null)} onSave={(title) => addNode({ kind: 'folder', title, ...place() })} />}
      {dialog === 'columns' && <ColumnsDialog columns={columns} userId={me.id} onChange={setColumns} onClose={() => setDialog(null)} />}
      {dialog === 'history' && <HistoryDialog id={id} onClose={() => setDialog(null)} />}
      {dialog === 'settings' && <SettingsDialog structure={structure} onClose={() => setDialog(null)} onRemoved={() => navigate({ to: '/structures' })} />}
      {typeof dialog === 'object' && dialog && 'rename' in dialog && (
        <FolderDialog initial={dialog.rename.title} onClose={() => setDialog(null)}
          onSave={(title) => run(() => api(`/structures/${id}/nodes/${dialog.rename.nodeId}`, { method: 'PUT', body: { title, config: {} } }))} />
      )}
      {typeof dialog === 'object' && dialog && 'generator' in dialog && (
        <GeneratorDialog kind={dialog.generator} initial={dialog.existing?.config} onClose={() => setDialog(null)}
          onSave={(config: Config) => dialog.existing
            ? run(() => api(`/structures/${id}/nodes/${dialog.existing!.id}`, { method: 'PUT', body: { title: '', config } }))
            : addNode({ kind: dialog.generator, config, parentId: scope })} />
      )}
    </div>
  )
}
