import '@testing-library/jest-dom/vitest';
import { describe, expect, it, vi } from 'vitest';
import { createEvent, fireEvent, render, screen } from '@testing-library/react';
import { Users } from 'lucide-react';
import { Sidebar } from './Sidebar';

describe('Sidebar', () => {
  it('items are links: a plain click stays in the app, Ctrl+click is left to the browser', () => {
    const onNavigate = vi.fn();
    render(
      <Sidebar
        mainItems={[{ to: '/users', label: 'Users', icon: Users }]}
        adminItems={[]}
        pathname="/users/1"
        navLabel="Main"
        mainHeading="Main"
        adminHeading="Admin"
        expandLabel="Expand"
        collapseLabel="Collapse"
        onNavigate={onNavigate}
      />,
    );
    const link = screen.getByRole('link', { name: 'Users' });
    expect(link).toHaveAttribute('href', '/users');
    expect(link).toHaveAttribute('aria-current', 'page');

    const ctrl = createEvent.click(link, { ctrlKey: true });
    // jsdom cannot navigate: stop the default only after the component has seen the event.
    let left = false;
    window.addEventListener('click', (e) => { left = !e.defaultPrevented; e.preventDefault(); }, { once: true });
    fireEvent(link, ctrl);
    expect(left).toBe(true);
    expect(onNavigate).not.toHaveBeenCalled();

    fireEvent.click(link);
    expect(onNavigate).toHaveBeenCalledWith('/users');
  });
});
