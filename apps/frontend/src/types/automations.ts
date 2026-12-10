import type { AutomationRule, TriggerType, ActionType, RuleStatus } from '@orbito/types';

export type { AutomationRule, TriggerType, ActionType, RuleStatus };

export interface CreateAutomationRuleRequest {
  name: string;
  description?: string;
  organizationId?: string;
  workspaceId?: string;
  projectId?: string;
  trigger?: TriggerType;
  triggerType: TriggerType;
  triggerConfig?: Record<string, unknown>;
  action?: ActionType;
  actionType: ActionType;
  actionConfig?: Record<string, unknown>;
  maxRunsPerHour?: number;
}

export interface AutomationControls {
  workspaceId: string;
  automationsPaused: boolean;
  workspaceRateLimitPerMin: number;
  defaultMaxRunsPerHour: number;
  maxTriggerDepth: number;
  circuitBreakerThreshold: number;
}

export interface AutomationExecutionUserBrief {
  id: string;
  firstName: string;
  lastName: string;
  email: string;
}

export interface AutomationExecutionItem {
  id: string;
  ruleId: string;
  ruleName: string;
  triggerType: string;
  actionType: string;
  success: boolean;
  errorMessage?: string;
  executionTime: number;
  triggerData?: Record<string, unknown>;
  actionResult?: Record<string, unknown>;
  triggeredById?: string;
  triggeredBy?: AutomationExecutionUserBrief;
  createdAt: string;
}

export interface PaginatedAutomationExecutions {
  items: AutomationExecutionItem[];
  total: number;
  page: number;
  limit: number;
}
