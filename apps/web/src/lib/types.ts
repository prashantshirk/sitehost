export type Role = 'user' | 'admin';
export type ProjectStatus = 'active' | 'paused' | 'deleted' | 'suspended';
export type DeploymentStatus = 'queued' | 'building' | 'publishing' | 'success' | 'failed' | 'cancelled';
export type DeploymentEnvironment = 'production' | 'preview';
export type DeploymentSource = 'zip' | 'github' | 'rollback' | 'redeploy';
export type Framework = 'plain' | 'react-vite' | 'vue-vite' | 'svelte-vite' | 'astro' | 'angular';
export type PackageManager = 'npm' | 'pnpm' | 'yarn';

export interface User { id: string; email: string; name: string; avatarUrl?: string; role: Role; emailVerified: boolean; createdAt: string; }
export interface Project {
  id: string; ownerId: string; name: string; slug: string; framework: Framework | string;
  rootDir: string; packageManager: PackageManager | string; nodeVersion: string; spaFallback: boolean;
  status: ProjectStatus; storageBytes: number; currentDeploymentId?: string; productionUrl: string;
  githubRepoId?: string; githubRepoFullName?: string; productionBranch?: string; previewDeployments?: boolean; createdAt: string; updatedAt: string;
}
export interface Deployment {
  id: string; projectId: string; source: DeploymentSource; status: DeploymentStatus;
  commitSha?: string; commitMessage?: string; commitAuthor?: string; branch?: string; framework: string;
  environment?: DeploymentEnvironment; url?: string; rollbackable?: boolean; projectName?: string; outputBytes?: number;
  errorSummary?: string; queuedAt: string; startedAt?: string; finishedAt?: string; createdAt: string;
}
export interface Notification { id: string; type: string; title: string; body: string; read: boolean; createdAt: string; }
export interface Usage { projects: number; projectsLimit: number; storageBytes: number; storageLimitBytes: number; deploymentsTotal: number; queuedJobs?: number; bandwidthBytes?: number; bandwidthMeasured?: boolean; }
export interface EnvVar { key: string; masked: string; updatedAt: string; }
export interface GithubStatus { configured: boolean; installUrl?: string; }
export interface GithubRepository {
  id: string; installationId: string; githubRepoId: number; fullName: string;
  defaultBranch: string; productionBranch: string; projectId?: string;
}
export interface CreateProjectInput {
  name: string; slug: string; framework: Framework; rootDir: string;
  packageManager: PackageManager; nodeVersion: string; spaFallback: boolean;
  githubRepoFullName?: string; productionBranch?: string; previewDeployments?: boolean;
}
export interface AdminOverview {
  users?: number; projects?: number; deployments?: number;
  storageBytes?: number; queued?: number; building?: number;
  [key: string]: unknown;
}
