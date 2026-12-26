export interface Item {
  id: number; key: string; projectKey: string; summary: string; typeName: string; typeKind: string
  statusName: string; statusCategory: 'todo' | 'doing' | 'done'; resolutionName: string | null; priorityName: string | null
  assigneeId: number | null; assigneeName: string | null; duedate: string | null
  originalEstimate: number | null; remainingEstimate: number | null; timeSpent: number; labels: string[]
  refOnly: boolean; restricted: boolean; canEdit: boolean; updatedAt: string
}
export interface Totals { count: number; done: number; originalEstimate: number; remainingEstimate: number; timeSpent: number; minDue: string | null; maxDue: string | null }
export interface Row { id: string; nodeId: number | null; kind: 'issue' | 'folder' | 'group'; title: string; parentId: string; depth: number; relation: string; issue: Item | null; totals: Totals | null }
export interface Config { jql?: string; relations?: string[]; depth?: number; field?: string; desc?: boolean }
export type GeneratorKind = 'insert' | 'extend' | 'filter' | 'group' | 'sort'
export interface Generator { id: number; parentId: number | null; kind: GeneratorKind; config: Config }
export interface Forest { rows: Row[]; generators: Generator[]; warnings: { nodeId: number; code: string; detail: string }[]; truncated: boolean }
export interface Column { key: string; title?: string; expr?: string }
