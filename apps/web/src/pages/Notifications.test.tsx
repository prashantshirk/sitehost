import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import Notifications from './Notifications';
import { NOTIFICATIONS_CHANGED } from '../components/shell/events';
import type { Notification } from '../lib/types';

const mocks = vi.hoisted(() => ({
  notifications: vi.fn<() => Promise<Notification[]>>(),
  markNotificationRead: vi.fn<(id: string) => Promise<unknown>>(),
  toast: vi.fn(),
}));

vi.mock('../lib/api', () => ({
  endpoints: { notifications: mocks.notifications, markNotificationRead: mocks.markNotificationRead },
  errorMessage: (err: unknown) => (err instanceof Error ? err.message : 'Something went wrong.'),
}));
vi.mock('../components/ui/sonner', () => ({ toast: mocks.toast }));

const note = (id: string): Notification => ({ id, read: false, type: 't', title: id, body: '', createdAt: '' });

describe('Notifications', () => {
  it('marks what it can and reports the rest when marking all as read', async () => {
    mocks.notifications.mockResolvedValue([note('first'), note('second')]);
    mocks.markNotificationRead.mockImplementation((id) =>
      id === 'second' ? Promise.reject(new Error('nope')) : Promise.resolve({}));
    const changed = vi.fn();
    window.addEventListener(NOTIFICATIONS_CHANGED, changed);
    render(<Notifications />);
    fireEvent.click(await screen.findByRole('button', { name: 'Mark all as read' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('1 of 2 could not be marked as read: nope');
    expect(screen.getAllByRole('button', { name: 'Mark read' })).toHaveLength(1);
    expect(screen.getByText('1 unread')).toBeInTheDocument();
    expect(changed).toHaveBeenCalledTimes(1);
    expect(mocks.toast).not.toHaveBeenCalled();
    window.removeEventListener(NOTIFICATIONS_CHANGED, changed);
  });
});
