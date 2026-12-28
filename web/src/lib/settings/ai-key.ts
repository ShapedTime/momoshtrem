import { isApiError } from '@/lib/api/client';
import type { AiKeyStatus } from '@/lib/api/contract';
import type { StatusKey } from '@/lib/status';
import { formatDate } from '@/lib/title/format';

/** Settings › AI & picks' Claude API key card (#287): what it says in each state. The key itself is never known here. */

/** Where a key is created. "Scope" there picks the workspace. */
export const CONSOLE_KEYS_URL = 'https://platform.claude.com/keys/api-keys';

export interface KeyView {
  pill: { status: StatusKey; label?: string };
  /** The key in use: where it comes from. Null when there's none, or only one that can't be read. */
  current: { label: string; help: string } | null;
  /** The saved key can't be opened: why, and what to do. */
  warning: { title: string; body: string } | null;
  /** The field shows without asking for it: there's no key to keep. */
  needsKey: boolean;
}

export function keyView(status: AiKeyStatus): KeyView {
  const fromEnv = status.source === 'env';
  if (status.unreadable) {
    const why = status.can_store
      ? 'SECRET_KEY on the server has changed since it was saved. Paste the key again, or remove it.'
      : 'The server has no valid SECRET_KEY any more. Put back the one it was saved with and restart momoshtrem, or remove the key.';
    const until = fromEnv ? 'Until then momoshtrem uses the key in the server’s .env.' : 'Until then picks, Ask and the mapping classifier are off.';
    return {
      pill: { status: 'warning', label: 'Can’t be read' },
      current: null,
      warning: { title: 'The saved key can’t be read', body: `${why} ${until}` },
      needsKey: status.can_store,
    };
  }
  if (status.source === 'none') return { pill: { status: 'not_configured' }, current: null, warning: null, needsKey: true };
  return {
    pill: { status: 'ok', label: 'In use' },
    current: fromEnv
      ? {
          label: 'From the server’s .env',
          help: status.can_store
            ? 'ANTHROPIC_API_KEY. A key saved here is used instead.'
            : 'ANTHROPIC_API_KEY. Saving a different one here needs SECRET_KEY in that file too: it encrypts the key.',
        }
      : { label: 'Saved here', help: status.updated_at ? `On ${formatDate(status.updated_at)}. Encrypted on the server.` : 'Encrypted on the server.' },
    warning: null,
    needsKey: false,
  };
}

/** Under the field when it's off: a key can't be saved without SECRET_KEY. */
export const NO_STORE_HELP =
  'Saving a key here needs SECRET_KEY in the server’s .env: it encrypts the key. Add one and restart momoshtrem, or set ANTHROPIC_API_KEY there instead.';

/** Why a save or a removal didn't go through. The server's own words when it answered: they never quote the key. */
export function keyProblem(error: Error | null): string | null {
  if (!error) return null;
  return isApiError(error) ? error.message : 'Couldn’t reach momoshtrem, so nothing changed. Try again in a moment.';
}

export const KEY_SAVED_TOAST = { title: 'Key saved', body: 'Picks, Ask and episode mapping use it from now on.' };

/** `status`: after the removal. */
export function keyRemovedToast(status: AiKeyStatus): { title: string; body: string } {
  return {
    title: 'Key removed',
    body:
      status.source === 'env'
        ? 'momoshtrem uses the one in the server’s .env now.'
        : 'Picks, Ask and the mapping classifier are off until there’s a new one.',
  };
}

/** The API doesn't say whether .env has a key too, so the confirmation covers both. */
export const REMOVE_KEY_CONFIRM = {
  title: 'Remove the saved Claude API key?',
  description:
    'momoshtrem goes back to the key in the server’s .env. Without one there, picks, Ask and the mapping classifier turn off. Settings and past conversations stay. The key itself keeps working until you delete it in the Claude Console.',
  confirmLabel: 'Remove key',
};
