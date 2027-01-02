export interface User {
  id: number
  username: string
  displayName: string
  email: string
  kind: string
  isAdmin: boolean
  active: boolean
  hqUsername: string | null
  locale: string
}
export interface Project { id: number; key: string; name: string; description: string; leadId: number | null; permissions: string[] }
export interface Named { id: number; name: string }
export interface IssueType extends Named { kind: 'epic' | 'standard' | 'subtask' }
export interface Version extends Named { description: string; released: boolean; archived: boolean; releaseDate: string | null }
export interface Component extends Named { description: string; leadId: number | null }
export interface ProjectConfig { types: IssueType[]; components: Component[]; versions: Version[] }
export interface Option { value: string; children?: string[] }
export interface CustomField extends Named { type: string; options: Option[] }
export interface Lookups {
  priorities: Named[]
  resolutions: Named[]
  statuses: (Named & { category: string; hqId: string | null })[]
  linkTypes: (Named & { outward: string; inward: string })[]
  customFields: CustomField[]
}
export interface ScreenField { field: string; required: boolean }

export interface Issue {
  id: number
  projectId: number
  projectKey: string
  typeId: number
  typeName: string
  typeKind: string
  key: string
  summary: string
  description: string
  environment: string
  statusId: number
  statusName: string
  statusCategory: 'todo' | 'doing' | 'done'
  resolutionName: string | null
  priorityId: number | null
  priorityName: string | null
  assigneeId: number | null
  assigneeName: string | null
  reporterId: number | null
  reporterName: string | null
  parentId: number | null
  epicId: number | null
  parentLinkId: number | null
  labels: string[]
  duedate: string | null
  originalEstimate: number | null
  remainingEstimate: number | null
  timeSpent: number
  custom: Record<string, unknown>
  componentIds: number[]
  fixVersionIds: number[]
  affectedVersionIds: number[]
  version: number
  voided: boolean
  refOnly: boolean
  restricted: boolean
  hqKey: string | null
  createdAt: string
  updatedAt: string
}
export interface Comment { id: number; authorId: number | null; authorName: string | null; body: string; createdAt: string; updatedAt: string }
export interface Attachment { id: number; authorName: string | null; filename: string; size: number; mime: string; createdAt: string }
export interface Worklog { id: number; authorId: number | null; authorName: string | null; seconds: number; startedAt: string; comment: string }
export interface Related { key: string; summary: string; typeKind: string; statusName: string; relation: string; refOnly: boolean; restricted: boolean }
export interface IssueView {
  issue: Issue
  extras: {
    comments: Comment[]
    attachments: Attachment[]
    worklogs: Worklog[]
    links: { id: number; label: string; key: string; summary: string; statusName: string }[]
    remoteLinks: { id: number; url: string; title: string }[]
    watchers: number
    watching: boolean
    votes: number
    voted: boolean
  }
  parents: Related[]
  children: Related[]
  permissions: string[]
  transitions: Transition[]
}
export interface Change { id: number; actorName: string | null; source: string; at: string; items: { field: string; fromText: string; toText: string }[] }
export interface Condition { all?: Condition[]; any?: Condition[]; type?: string; roleId?: number; groupId?: number; permission?: string }
export interface Transition {
  id: string
  name: string
  from: number[]
  to: number
  condition?: Condition
  screen?: { field: string; required?: boolean }[]
  validators?: { type: string; field?: string }[]
  postFunctions?: { type: string; resolutionId?: number; field?: string; value?: unknown }[]
  hqId?: string
  evidence?: string
  unverified?: boolean
}
export interface Definition { statuses: number[]; initial: number; transitions: Transition[]; unverifiedStatuses?: number[] }
export interface Workflow { id: number; name: string; definition: Definition; draft: Definition | null }
