import { Button, Checkbox, Input } from '@douyinfe/semi-ui-19'
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useT } from '../i18n'
import { api } from '../lib/api'
import { useAction } from '../lib/hooks'

interface Token { set: boolean; masked?: string; expiresAt?: string; status?: string }
interface Pref { event: string; email: boolean; inApp: boolean }

export default function Profile() {
  const { t } = useT()
  const act = useAction()
  const token = useQuery({ queryKey: ['token'], queryFn: () => api<Token>('/me/hq-token') }).data
  const prefs = useQuery({ queryKey: ['prefs'], queryFn: () => api<Pref[]>('/me/notify-prefs') }).data
  const [form, setForm] = useState({ token: '', expiresAt: '' })
  const set = (p: Pref, change: Partial<Pref>) => act(() => api('/me/notify-prefs', { method: 'PUT', body: [{ ...p, ...change }] }), ['prefs'])
  return (
    <>
      <div className="card">
        <h3>{t('token.title')}</h3>
        <p className="muted">{t('token.hint')}</p>
        {token?.set && (
          <div className="row" style={{ marginBottom: 12 }}>
            <span>{token.masked}</span><span>{t('token.expires')} {token.expiresAt}</span><span>{t(`token.status.${token.status}` as 'token.status.valid')}</span>
            <Button size="small" type="danger" onClick={() => act(() => api('/me/hq-token', { method: 'DELETE' }), ['token'])}>{t('common.remove')}</Button>
          </div>
        )}
        <div className="row">
          <Input aria-label={t('token.title')} mode="password" autoComplete="off" style={{ width: 320 }} value={form.token} onChange={(v) => setForm({ ...form, token: v })} />
          <Input aria-label={t('token.expires')} type="date" style={{ width: 180 }} value={form.expiresAt} onChange={(v) => setForm({ ...form, expiresAt: v })} />
          <Button theme="solid" disabled={!form.token || !form.expiresAt} onClick={async () => { if (await act(() => api('/me/hq-token', { method: 'PUT', body: form }), ['token'])) setForm({ token: '', expiresAt: '' }) }}>{t('common.save')}</Button>
        </div>
      </div>
      <div className="card">
        <h3>{t('prefs.title')}</h3>
        <table className="grid">
          <thead><tr><th>{t('prefs.event')}</th><th>{t('prefs.inApp')}</th><th>{t('prefs.email')}</th></tr></thead>
          <tbody>
            {prefs?.map((p) => (
              <tr key={p.event}>
                <td>{t(`prefs.${p.event}` as 'prefs.created')}</td>
                <td><Checkbox aria-label={`${p.event} ${t('prefs.inApp')}`} checked={p.inApp} onChange={(e) => set(p, { inApp: !!e.target.checked })} /></td>
                <td><Checkbox aria-label={`${p.event} ${t('prefs.email')}`} checked={p.email} onChange={(e) => set(p, { email: !!e.target.checked })} /></td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </>
  )
}
