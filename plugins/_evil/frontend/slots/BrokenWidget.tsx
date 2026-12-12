// Throws on every render (a plugin bug or a hostile widget): contained by the plugin's ErrorBoundary.
export default function BrokenWidget(): never {
  throw new Error('evil widget: render failure');
}
