/// <reference types="vitest/globals" />
import { renderToStaticMarkup } from 'react-dom/server';
import ResourceSearchItem from './ResourceSearchItem';

it('renders the resource name without nested interactive controls inside the search option', () => {
  const item = { id: '1', type: 'resource', module: 'inventory', title: 'Server', link_path: '/inventory' };
  const html = renderToStaticMarkup(<ResourceSearchItem item={item} onSelect={vi.fn()} />);
  const option = new DOMParser().parseFromString(`<li role="option">${html}</li>`, 'text/html');
  expect(option.body.textContent).toBe(item.title);
  expect(option.querySelector('button, a, input, [tabindex]')).toBeNull();
});
