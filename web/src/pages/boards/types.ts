export interface Column { name: string; statusIds: number[]; wipLimit: number }
export interface Board { id: number; name: string; type: 'scrum' | 'kanban'; projectKey: string; columns: Column[]; canManage: boolean; jql: string; swimlane: '' | 'epic' | 'assignee'; quickFilters: { name: string; jql: string }[] }
export interface Sprint { id: number; name: string; goal: string; state: 'future' | 'active' | 'closed'; startAt: string | null; endAt: string | null }
export interface Card {
  id: number; key: string; summary: string; typeName: string; statusId: number; statusName: string; statusCategory: 'todo' | 'doing' | 'done'
  priorityName: string | null; assigneeName: string | null; remainingEstimate: number | null; sprintId: number | null; assigneeId: number | null; epicId: number | null; epicName: string | null
}
export interface BoardView { board: Board; sprint: Sprint | null; cards: Card[]; truncated: boolean }
export interface Backlog { board: Board; sprints: { sprint: Sprint; cards: Card[] }[]; closed: Sprint[]; cards: Card[]; truncated: boolean }
