import { Link, useParams } from '@tanstack/react-router'
import { useT } from '../i18n'
import { useProjectConfig, useProjects } from '../lib/hooks'

export default function ProjectPage() {
  const { t } = useT()
  const { key } = useParams({ strict: false }) as { key: string }
  const projects = useProjects()
  const project = projects.data?.find((p) => p.key === key)
  const config = useProjectConfig(project ? key : undefined).data
  if (projects.data && !project) return <div className="card">{t('error.not_found')}</div>
  return (
    <div className="card">
      <h3>{project?.name} <span className="muted">{project?.key}</span></h3>
      {project?.description && <p>{project.description}</p>}
      <p className="row">
        <Link to="/search" search={{ jql: `project = ${key} ORDER BY updated DESC` }}>{t('nav.issues')}</Link>
        <Link to="/projects/$key/versions" params={{ key }}>{t('settings.versions')}</Link>
      </p>
      <p className="muted">{t('field.type')}：{config?.types.map((x) => x.name).join('、')}</p>
    </div>
  )
}
