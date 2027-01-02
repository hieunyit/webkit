/**
 * Window event the app dispatches when the session is lost (a 401 inside the app), just before it leaves for the
 * sign-in page. Forms opted in with `useWebkitForm({ draftKey })` save their unsaved edits on it.
 */
export const SESSION_LOST_EVENT = 'wk:session-lost';

let draftOwner: string | null = null;

/**
 * The id of the signed-in user, kept by AuthProvider. A form draft records it when saved and is restored only while
 * the same user is signed in, so someone who signs in next in the same tab never sees another person's edits.
 */
export function setDraftOwner(userId: string | null): void {
  draftOwner = userId;
}

/** See setDraftOwner: null while nobody is known to be signed in. */
export function getDraftOwner(): string | null {
  return draftOwner;
}
