const SESSION_ACTIVITY_SYNC_MS = 65_000;

/** Keep an active session fresh after real user interaction without adding listeners to the initial shell chunk. */
export function watchSessionActivity(refreshSession: () => Promise<void>): () => void {
  let lastSync = Date.now();
  const syncAfterActivity = () => {
    const now = Date.now();
    if (now - lastSync < SESSION_ACTIVITY_SYNC_MS) return;
    lastSync = now;
    void refreshSession();
  };
  window.addEventListener('pointerdown', syncAfterActivity);
  window.addEventListener('keydown', syncAfterActivity);
  return () => {
    window.removeEventListener('pointerdown', syncAfterActivity);
    window.removeEventListener('keydown', syncAfterActivity);
  };
}
