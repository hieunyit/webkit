/**
 * Window event the app dispatches when the session is lost (a 401 inside the app), just before it leaves for the
 * sign-in page. Forms opted in with `useWebkitForm({ draftKey })` save their unsaved edits on it.
 */
export const SESSION_LOST_EVENT = 'wk:session-lost';
