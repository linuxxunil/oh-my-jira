import { Button, Input } from '@douyinfe/semi-ui-19'
import { useState } from 'react'
import { useT } from '../i18n'
import { api } from '../lib/api'
import { errorText } from '../lib/hooks'

export default function Login({ onLogin }: { onLogin: () => void }) {
  const { t } = useT()
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  return (
    <form className="card login" onSubmit={async (e) => {
      e.preventDefault()
      setBusy(true)
      setError('')
      try {
        await api('/login', { body: { username, password } })
        onLogin()
      } catch (err) {
        setError(errorText(err))
      } finally {
        setBusy(false)
      }
    }}>
      <h3>{t('app.name')}</h3>
      <div className="stack">
        <Input aria-label={t('login.username')} placeholder={t('login.username')} value={username} onChange={setUsername} autoFocus autoComplete="username" />
        <Input aria-label={t('login.password')} placeholder={t('login.password')} mode="password" value={password} onChange={setPassword} autoComplete="current-password" />
        {error && <div role="alert" className="form-error">{error}</div>}
        <Button theme="solid" htmlType="submit" loading={busy} block>{t('login.submit')}</Button>
      </div>
    </form>
  )
}
