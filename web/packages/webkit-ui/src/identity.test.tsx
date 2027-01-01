import '@testing-library/jest-dom/vitest';
import { describe, expect, it } from 'vitest';
import { render, screen } from '@testing-library/react';
import { Avatar, CopyableValue } from './components/primitives';

const ID = '01900000-0000-7000-8000-0000000e2e01';

describe('CopyableValue', () => {
  it('shortens a UUID and keeps the full value in the tooltip and on the copy button', () => {
    render(<CopyableValue value={ID} />);
    expect(screen.getByText('01900000…')).toHaveAttribute('title', ID);
    expect(screen.getByRole('button', { name: new RegExp(ID) })).toBeInTheDocument();
  });

  it('shows other values, and a UUID with `full`, unchanged', () => {
    render(<><CopyableValue value="10.0.4.21" /><CopyableValue value={ID} full /></>);
    expect(screen.getByText('10.0.4.21')).toBeInTheDocument();
    expect(screen.getByText(ID)).toBeInTheDocument();
  });

  it('iconOnly: no value on the page, only the labelled button', () => {
    render(<CopyableValue value={ID} iconOnly label="Copy ID" />);
    expect(screen.queryByText(/01900000/)).not.toBeInTheDocument();
    expect(screen.getByRole('button')).toHaveTextContent('Copy ID');
    expect(screen.getByRole('button')).toHaveAttribute('title', ID);
  });
});

describe('Avatar', () => {
  it('takes the first and last word, skips words that are not letters, and falls back to the e-mail', () => {
    const { container } = render(<><Avatar name="Bùi Khánh Linh 14" /><Avatar email="an@x.test" /></>);
    expect([...container.children].map((e) => e.textContent)).toEqual(['BL', 'AN']);
  });

  it('gives one person the same colour everywhere', () => {
    const { container } = render(<><Avatar name="A B" email="a@x.test" /><Avatar name="Renamed" email="a@x.test" /></>);
    const [a, b] = [...container.children].map((e) => e.className);
    expect(a).toBe(b);
  });
});
