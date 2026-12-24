import type { Deployment } from '../../lib/types';
import type { useAsync } from '../shared';

export type DeploymentsState = ReturnType<typeof useAsync<Deployment[]>>;
