import type {
  AdminOverview, CreateProjectInput, Deployment, DeploymentEnvironment, EnvVar, GithubRepository,
  GithubStatus, Notification, Project, Usage, User,
} from './types';

export const TOKEN_KEY = 'shp_token';
let tokenProvider: (() => string | null) | null = null;
export function setTokenProvider(fn: (() => string | null) | null) { tokenProvider = fn; }
export function getToken(): string | null {
  return tokenProvider?.() ?? localStorage.getItem(TOKEN_KEY);
}

export class ApiError extends Error {
  code: string; status: number; requestId?: string;
  constructor(message: string, code = 'error', status = 0, requestId?: string) {
    super(message); this.code = code; this.status = status; this.requestId = requestId;
  }
}

function parseError(status: number, body: unknown): ApiError {
  const e = (body as { error?: { code?: string; message?: string; requestId?: string } })?.error;
  if (e?.message) return new ApiError(e.message, e.code ?? 'error', status, e.requestId);
  return new ApiError(status === 0 ? 'Network error — is the API running on :8080?' : `Request failed (${status})`, 'http_error', status);
}

export async function api<T>(path: string, init: RequestInit = {}): Promise<T> {
  const token = getToken();
  let res: Response;
  try {
    res = await fetch(path, {
      ...init,
      headers: {
        ...(init.body ? { 'Content-Type': 'application/json' } : {}),
        ...(token ? { Authorization: `Bearer ${token}` } : {}),
        ...init.headers,
      },
    });
  } catch { throw parseError(0, null); }
  const text = await res.text();
  let body: unknown = null;
  if (text) { try { body = JSON.parse(text); } catch { body = text; } }
  if (!res.ok) throw parseError(res.status, body);
  return body as T;
}

const post = <T,>(p: string, body?: unknown) =>
  api<T>(p, { method: 'POST', body: body === undefined ? undefined : JSON.stringify(body) });

export const endpoints = {
  devLogin: (email: string, name: string) => post<{ token: string; user: User }>('/api/dev/login', { email, name }),
  me: () => api<User>('/api/me'),
  updateMe: (body: { name?: string; avatarUrl?: string }) =>
    api<User>('/api/me', { method: 'PATCH', body: JSON.stringify(body) }),
  usage: () => api<Usage>('/api/usage'),
  notifications: () => api<Notification[]>('/api/notifications'),
  markNotificationRead: (id: string) => post<Notification>(`/api/notifications/${id}/read`),
  projects: () => api<Project[]>('/api/projects'),
  createProject: (input: CreateProjectInput) => post<Project>('/api/projects', input),
  project: (id: string) => api<Project>(`/api/projects/${id}`),
  updateProject: (id: string, patch: Partial<CreateProjectInput>) =>
    api<Project>(`/api/projects/${id}`, { method: 'PATCH', body: JSON.stringify(patch) }),
  deleteProject: (id: string) => api<Project>(`/api/projects/${id}`, { method: 'DELETE' }),
  deleteProjectPermanently: (id: string) => api(`/api/projects/${id}?permanent=true`, { method: 'DELETE' }),
  pauseProject: (id: string) => post<Project>(`/api/projects/${id}/pause`),
  resumeProject: (id: string) => post<Project>(`/api/projects/${id}/resume`),
  restoreProject: (id: string) => post<Project>(`/api/projects/${id}/restore`),
  projectDeployments: (id: string) => api<Deployment[]>(`/api/projects/${id}/deployments`),
  deployments: () => api<Deployment[]>('/api/deployments'),
  createDeployment: (id: string, repositoryId: string, options: { environment?: DeploymentEnvironment; branch?: string } = {}) =>
    post<Deployment>(`/api/projects/${id}/deployments`, { repositoryId, ...options }),
  promoteDeployment: (id: string) => post<Deployment>(`/api/deployments/${id}/promote`),
  deployment: (id: string) => api<Deployment>(`/api/deployments/${id}`),
  deploymentLogs: (id: string) => api<{ lines: string[] }>(`/api/deployments/${id}/logs`),
  redeploy: (id: string) => post<Deployment>(`/api/deployments/${id}/redeploy`),
  rollback: (id: string) => post<Deployment>(`/api/deployments/${id}/rollback`),
  cancelDeployment: (id: string) => post<Deployment>(`/api/deployments/${id}/cancel`),
  envVars: (id: string) => api<EnvVar[]>(`/api/projects/${id}/env`),
  putEnvVar: (id: string, key: string, value: string) =>
    api<EnvVar>(`/api/projects/${id}/env`, { method: 'PUT', body: JSON.stringify({ key, value }) }),
  deleteEnvVar: (id: string, key: string) =>
    api<unknown>(`/api/projects/${id}/env?key=${encodeURIComponent(key)}`, { method: 'DELETE' }),
  githubStatus: () => api<GithubStatus>('/api/github/status'),
  githubRepositories: () => api<GithubRepository[]>('/api/github/repositories'),
  registerGithubInstallation: (installationId: number, state: string) => post('/api/github/installations', { installationId, state }),
  claimGithubInstallationsOAuth: (code: string) => post('/api/github/installations/oauth', { code }),
  detectGithubRepository: (id: string, params?: { branch?: string; rootDir?: string }) => {
    const q = new URLSearchParams();
    if (params?.branch) q.set('branch', params.branch);
    if (params?.rootDir) q.set('rootDir', params.rootDir);
    const qs = q.toString();
    return api<{ framework: CreateProjectInput['framework']; packageManager: CreateProjectInput['packageManager']; rootDir?: string; spaFallback: boolean; detected: boolean }>(
      `/api/github/repositories/${id}/detect${qs ? `?${qs}` : ''}`,
    );
  },
  githubRepositoryBranches: (id: string) =>
    api<{ branches: string[] }>(`/api/github/repositories/${id}/branches`),
  linkGithubRepository: (body: Record<string, unknown>) => post<GithubRepository>('/api/github/repositories', body),
  adminOverview: () => api<AdminOverview>('/api/admin/overview'),
  adminUsers: () => api<User[]>('/api/admin/users'),
  adminProjects: () => api<Project[]>('/api/admin/projects'),
  adminDeployments: () => api<Deployment[]>('/api/admin/deployments'),
  suspendProject: (id: string) => post<Project>(`/api/admin/projects/${id}/suspend`),
  unsuspendProject: (id: string) => post<Project>(`/api/admin/projects/${id}/unsuspend`),
  adminSetQuota: (id: string, quotaStorageBytes: number | null) =>
    post<Project>(`/api/admin/projects/${id}/quota`, { quotaStorageBytes }),
  adminCancelDeployment: (id: string) => post(`/api/admin/deployments/${id}/cancel`),
  adminAudit: () => api<Array<Record<string, unknown>>>('/api/admin/audit'),
};

/** ZIP upload with real progress via XHR (fetch has no upload progress). */
export function uploadZip(projectId: string, file: File, onProgress: (pct: number) => void, environment: DeploymentEnvironment = 'production'): Promise<Deployment> {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest();
    xhr.open('POST', `/api/projects/${projectId}/deployments`);
    const token = getToken();
    if (token) xhr.setRequestHeader('Authorization', `Bearer ${token}`);
    xhr.upload.onprogress = (e) => { if (e.lengthComputable) onProgress(Math.round((e.loaded / e.total) * 100)); };
    xhr.onload = () => {
      let body: unknown = null;
      try { body = JSON.parse(xhr.responseText); } catch { /* ignore */ }
      if (xhr.status >= 200 && xhr.status < 300) resolve(body as Deployment);
      else reject(parseError(xhr.status, body));
    };
    xhr.onerror = () => reject(parseError(0, null));
    const form = new FormData();
    form.append('environment', environment);
    form.append('file', file);
    xhr.send(form);
  });
}

/** SSE log stream via fetch so we can send the Authorization header. */
export async function streamLogs(
  deploymentId: string,
  onLine: (line: string) => void,
  signal: AbortSignal,
): Promise<void> {
  const token = getToken();
  const res = await fetch(`/api/deployments/${deploymentId}/logs/stream`, {
    headers: { Accept: 'text/event-stream', ...(token ? { Authorization: `Bearer ${token}` } : {}) },
    signal,
  });
  if (!res.ok || !res.body) {
    let body: unknown = null;
    try { body = await res.json(); } catch { /* ignore */ }
    throw parseError(res.status, body);
  }
  const reader = res.body.getReader();
  const decoder = new TextDecoder();
  let buffer = '';
  for (;;) {
    const { done, value } = await reader.read();
    if (done) break;
    buffer += decoder.decode(value, { stream: true });
    let idx: number;
    while ((idx = buffer.indexOf('\n\n')) >= 0) {
      const block = buffer.slice(0, idx); buffer = buffer.slice(idx + 2);
      let event = 'message'; const dataLines: string[] = [];
      for (const line of block.split('\n')) {
        if (line.startsWith('event:')) event = line.slice(6).trim();
        else if (line.startsWith('data:')) dataLines.push(line.slice(5).trim());
      }
      if (event === 'done') return;
      const data = dataLines.join('\n');
      if (!data) continue;
      try {
        const parsed = JSON.parse(data) as { line?: string };
        onLine(parsed.line ?? data);
      } catch { onLine(data); }
    }
  }
}

export function errorMessage(err: unknown): string {
  if (err instanceof ApiError) return err.requestId ? `${err.message} (request ${err.requestId})` : err.message;
  return err instanceof Error ? err.message : 'Something went wrong.';
}
