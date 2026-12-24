import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it, vi } from 'vitest';
import {
  ConfirmButton, DeploymentChip, DeploymentRow, EmptyState, ErrorState,
  ProjectChip, UsageBar,
} from './shared';
import type { Deployment } from '../lib/types';

const deployment: Deployment = {
  id: 'dep-123456789', projectId: 'proj-1', source: 'github', status: 'success',
  commitSha: 'abcdef1234567', branch: 'main', framework: 'react-vite',
  queuedAt: '2026-12-19T11:59:00Z', startedAt: '2026-12-19T12:00:00Z',
  finishedAt: '2026-12-19T12:00:42Z', createdAt: '2026-12-19T11:59:00Z',
};

describe('status chips', () => {
  it('labels successful deployments as Ready, others verbatim', () => {
    const { rerender } = render(<DeploymentChip status="success" />);
    expect(screen.getByText('Ready')).toBeInTheDocument();
    rerender(<DeploymentChip status="building" />);
    expect(screen.getByText('building')).toBeInTheDocument();
    rerender(<DeploymentChip status="failed" />);
    expect(screen.getByText('failed')).toBeInTheDocument();
  });

  it('renders project status', () => {
    render(<ProjectChip status="paused" />);
    expect(screen.getByText('paused')).toBeInTheDocument();
  });
});

describe('DeploymentRow', () => {
  it('links to deployment, shows short sha, branch and duration', () => {
    render(
      <MemoryRouter>
        <ul><DeploymentRow d={deployment} showProject /></ul>
      </MemoryRouter>,
    );
    expect(screen.getByRole('link', { name: /abcdef1/ })).toHaveAttribute(
      'href', '/deployments/dep-123456789',
    );
    expect(screen.getByText('main')).toBeInTheDocument();
    expect(screen.getByText('Ready')).toBeInTheDocument();
    expect(screen.getByText('42s')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Project' })).toHaveAttribute('href', '/projects/proj-1');
  });

  it('badges the environment and prefers the commit message, with a Visit link when viewable', () => {
    const { rerender } = render(<MemoryRouter><ul><DeploymentRow d={deployment} /></ul></MemoryRouter>);
    expect(screen.getByText('Production')).toBeInTheDocument();
    expect(screen.queryByRole('link', { name: /Visit/ })).not.toBeInTheDocument();

    rerender(
      <MemoryRouter>
        <ul>
          <DeploymentRow showProject d={{
            ...deployment, environment: 'preview', commitMessage: 'Add hero\n\nbody', projectName: 'Portfolio', url: 'https://p.test',
          }} />
        </ul>
      </MemoryRouter>,
    );
    expect(screen.getByText('Preview')).toBeInTheDocument();
    expect(screen.queryByText('Production')).not.toBeInTheDocument();
    expect(screen.getByRole('link', { name: /Add hero/ })).toHaveAttribute('href', '/deployments/dep-123456789');
    expect(screen.getByRole('link', { name: 'Portfolio' })).toHaveAttribute('href', '/projects/proj-1');
    expect(screen.getByRole('link', { name: /Visit/ })).toHaveAttribute('href', 'https://p.test');
  });

  it('surfaces error summary for failed zip deployments', () => {
    render(
      <MemoryRouter>
        <ul>
          <DeploymentRow d={{
            ...deployment, source: 'zip', status: 'failed', commitSha: undefined,
            branch: undefined, errorSummary: 'build output has no index.html',
          }} />
        </ul>
      </MemoryRouter>,
    );
    expect(screen.getByText(/zip deployment/i)).toBeInTheDocument();
    expect(screen.getByText('build output has no index.html')).toBeInTheDocument();
  });
});

describe('ConfirmButton', () => {
  it('requires a second click before confirming, Keep cancels', async () => {
    const onConfirm = vi.fn(async () => {});
    render(<ConfirmButton label="Delete" confirmLabel="Yes, delete" onConfirm={onConfirm} />);

    fireEvent.click(screen.getByRole('button', { name: 'Delete' }));
    expect(onConfirm).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole('button', { name: 'Keep' }));
    expect(screen.getByRole('button', { name: 'Delete' })).toBeInTheDocument();
    expect(onConfirm).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole('button', { name: 'Delete' }));
    fireEvent.click(screen.getByRole('button', { name: 'Yes, delete' }));
    await waitFor(() => expect(onConfirm).toHaveBeenCalledTimes(1));
    await waitFor(() => expect(screen.getByRole('button', { name: 'Delete' })).toBeInTheDocument());
  });

  it('respects disabled state', () => {
    render(<ConfirmButton label="Delete" confirmLabel="Yes" onConfirm={() => {}} disabled />);
    expect(screen.getByRole('button', { name: 'Delete' })).toBeDisabled();
  });
});

describe('UsageBar / states', () => {
  it('clamps percentage at 100 and exposes progressbar semantics', () => {
    render(<UsageBar used={150} limit={100} label="Storage" />);
    const bar = screen.getByRole('progressbar', { name: 'Storage' });
    expect(bar).toHaveAttribute('aria-valuenow', '100');
    expect(screen.getByText('100% used')).toBeInTheDocument();
  });

  it('empty and error states render copy and retry action', () => {
    const onRetry = vi.fn();
    const { rerender } = render(<EmptyState title="No projects yet" body="Create one." />);
    expect(screen.getByText('No projects yet')).toBeInTheDocument();

    rerender(<ErrorState message="API down" onRetry={onRetry} />);
    expect(screen.getByRole('alert')).toHaveTextContent('API down');
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }));
    expect(onRetry).toHaveBeenCalledTimes(1);
  });
});

describe('ConfirmButton', () => {
  it('blocks a pending confirmation once disabled', () => {
    const onConfirm = vi.fn();
    const button = (disabled: boolean) => <ConfirmButton label="Delete" confirmLabel="Yes, delete" disabled={disabled} onConfirm={onConfirm} />;
    const view = render(button(false));
    fireEvent.click(screen.getByRole('button', { name: 'Delete' }));
    view.rerender(button(true));
    expect(screen.getByRole('button', { name: 'Yes, delete' })).toBeDisabled();
  });
});
