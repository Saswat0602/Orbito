export interface AiConversation {
  id: string;
  title: string;
  sessionId: string;
  createdAt: string;
  updatedAt: string;
  messages?: AiChatMessage[];
}

export interface AiContextReference {
  id: string;
  type: 'project' | 'task' | 'sprint';
  key?: string;
  title: string;
  subtitle?: string;
  url: string;
  workspaceId?: string;
  projectId?: string;
}

export interface AiProposedFieldDiff {
  field: string;
  label: string;
  before: string;
  after: string;
}

export interface AiTaskChangeFields {
  title?: string;
  description?: string;
  statusId?: string;
  statusName?: string;
  priority?: string;
  type?: string;
  dueDate?: string;
  assigneeIds?: string[];
  sprintId?: string;
  sprintName?: string;
}

export interface AiProposedTaskAction {
  proposalId: string;
  actionType: 'UPDATE_TASK' | 'CREATE_TASK';
  taskId?: string;
  taskKey?: string;
  taskTitle: string;
  taskUrl?: string;
  projectId: string;
  projectName?: string;
  summary: string;
  expectedVersion?: number;
  changes: AiTaskChangeFields;
  diffs: AiProposedFieldDiff[];
}

export interface AiConfirmedTaskAction {
  proposalId: string;
  actionType: 'UPDATE_TASK' | 'CREATE_TASK';
  taskId?: string;
  projectId?: string;
  expectedVersion?: number;
  changes: AiTaskChangeFields;
}

export interface AiApplyChangesRequest {
  actions: AiConfirmedTaskAction[];
}

export interface AiAppliedActionResult {
  proposalId: string;
  actionType: string;
  taskId?: string;
  title?: string;
  taskUrl?: string;
  success: boolean;
  error?: string;
}

export interface AiApplyChangesResponse {
  success: boolean;
  results: AiAppliedActionResult[];
}

export interface AiChatMessage {
  id?: string;
  role: 'user' | 'assistant' | 'system';
  content: string;
  timestamp?: string;
  references?: AiContextReference[];
  proposedActions?: AiProposedTaskAction[];
  actions?: Array<{
    type: string;
    description: string;
    payload?: Record<string, unknown>;
  }>;
}

export interface AiChatRequest {
  message: string;
  history?: Array<{
    role: 'user' | 'assistant' | 'system';
    content: string;
  }>;
  workspaceId?: string;
  projectId?: string;
  sessionId?: string;
  currentOrganizationId?: string;
}

export interface AiChatResponse {
  message: string;
  success: boolean;
  error?: string;
  conversationId?: string;
  references?: AiContextReference[];
  proposedActions?: AiProposedTaskAction[];
  actions?: Array<{
    type: string;
    description: string;
    payload?: Record<string, unknown>;
  }>;
}

export interface GenerateDescriptionRequest {
  title: string;
  taskType?: string;
}

export interface GenerateDescriptionResponse {
  description: string;
  success: boolean;
  error?: string;
}

export interface TestAiConnectionRequest {
  apiKey: string;
  model: string;
  apiUrl: string;
}

export interface TestAiConnectionResponse {
  success: boolean;
  message?: string;
  error?: string;
}
