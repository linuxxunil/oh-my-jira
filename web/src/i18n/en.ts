import type zh from './zh-TW'

const en: Record<keyof typeof zh, string> = {
  'app.name': 'oh-my-jira',
  'env.dev': 'Development',
  'env.uat': 'UAT',
  'nav.projects': 'Projects',
  'nav.issues': 'Issues',
  'nav.boards': 'Boards',
  'nav.structure': 'Structure',
  'nav.create': 'Create',
  'common.save': 'Save',
  'common.cancel': 'Cancel',
  'common.loading': 'Loading…',
  'common.none': 'None',
  'error.generic': 'Error: {code}',
}
export default en
