import { act, render, screen } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { describe, expect, it, vi } from 'vitest';
import { NotificationBell } from './NotificationBell';
import { NOTIFICATIONS_CHANGED } from './events';
import type { Notification } from '../../lib/types';

const notifications = vi.hoisted(() => vi.fn<() => Promise<Notification[]>>());
vi.mock('../../lib/api', () => ({ endpoints: { notifications } }));

const note = (id: string, read: boolean) => ({ id, read, type: 't', title: id, body: '', createdAt: '' });

describe('NotificationBell', () => {
  it('labels the unread count and refreshes when notifications change', async () => {
    notifications.mockResolvedValueOnce([note('a', false), note('b', false), note('c', true)])
      .mockResolvedValue([note('a', true)]);
    render(<MemoryRouter><NotificationBell /></MemoryRouter>);
    expect(await screen.findByRole('link', { name: 'Notifications, 2 unread' })).toHaveTextContent('2');
    act(() => { window.dispatchEvent(new Event(NOTIFICATIONS_CHANGED)); });
    expect(await screen.findByRole('link', { name: 'Notifications' })).toHaveTextContent('');
  });
});
