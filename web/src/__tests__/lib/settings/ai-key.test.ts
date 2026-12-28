import { ApiError } from '@/lib/api/client';
import type { AiKeyStatus } from '@/lib/api/contract';
import { keyProblem, keyRemovedToast, keyView } from '@/lib/settings/ai-key';

/** The Claude API key card's words (#287). */

const status = (overrides: Partial<AiKeyStatus> = {}): AiKeyStatus => ({
  source: 'saved',
  updated_at: '2026-10-02T12:00:00Z',
  can_store: true,
  unreadable: false,
  ...overrides,
});

describe('keyView', () => {
  it('a saved key: when it was saved', () => {
    expect(keyView(status())).toEqual({
      pill: { status: 'ok', label: 'In use' },
      current: { label: 'Saved here', help: 'On Oct 2, 2026. Encrypted on the server.' },
      warning: null,
      needsKey: false,
    });
  });

  it('the env’s key: a saved one would win, if the server can keep one', () => {
    expect(keyView(status({ source: 'env', updated_at: null })).current).toEqual({
      label: 'From the server’s .env',
      help: 'ANTHROPIC_API_KEY. A key saved here is used instead.',
    });
    expect(keyView(status({ source: 'env', updated_at: null, can_store: false })).current?.help).toMatch(/needs SECRET_KEY/);
  });

  it('no key: asks for one', () => {
    expect(keyView(status({ source: 'none', updated_at: null }))).toMatchObject({ pill: { status: 'not_configured' }, current: null, needsKey: true });
  });

  it('an unreadable key: why, what runs meanwhile, and a field only when it can be saved', () => {
    const changed = keyView(status({ source: 'none', unreadable: true }));
    expect(changed).toMatchObject({ pill: { status: 'warning' }, current: null, needsKey: true });
    expect(changed.warning?.body).toMatch(/SECRET_KEY on the server has changed.*Until then picks, Ask and the mapping classifier are off\.$/);
    expect(keyView(status({ source: 'env', unreadable: true })).warning?.body).toMatch(/Until then momoshtrem uses the key in the server’s \.env\.$/);

    const gone = keyView(status({ source: 'none', unreadable: true, can_store: false }));
    expect(gone.needsKey).toBe(false);
    expect(gone.warning?.body).toMatch(/no valid SECRET_KEY any more\. Put back the one/);
  });
});

it('keyProblem: the server’s own words, or that nothing changed', () => {
  expect(keyProblem(null)).toBeNull();
  expect(keyProblem(new ApiError(422, 'validation_error', 'Anthropic doesn’t accept that key.', 'api_key'))).toBe('Anthropic doesn’t accept that key.');
  expect(keyProblem(new TypeError('Failed to fetch'))).toMatch(/^Couldn’t reach momoshtrem/);
});

it('keyRemovedToast: what runs now', () => {
  expect(keyRemovedToast(status({ source: 'env' })).body).toMatch(/\.env now/);
  expect(keyRemovedToast(status({ source: 'none' })).body).toMatch(/are off until/);
});
