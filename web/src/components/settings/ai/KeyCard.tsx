'use client';

import { type FormEvent, useId, useRef, useState } from 'react';
import { ExternalLink, RefreshCw } from 'lucide-react';
import { Banner, Button, Input, StatusPill } from '@/components/ui';
import type { AiKeyStatus } from '@/lib/api/contract';
import { CONSOLE_KEYS_URL, keyView, NO_STORE_HELP } from '@/lib/settings/ai-key';
import { SettingRow, SettingsCard } from '../SettingsCard';

interface KeyCardProps {
  /** Undefined when it didn't load (the section waits for it first). */
  status: AiKeyStatus | undefined;
  onRetry: () => void;
  saving: boolean;
  /** Why the last save didn't go through. */
  error: string | null;
  /** Reads the key when the request is built, so nothing but the field ever holds it. Rejects when it isn't saved. */
  onSave: (readKey: () => string) => Promise<unknown>;
  /** The field changed: what was wrong with the last key may no longer hold. */
  onEdit: () => void;
  removing: boolean;
  /** Asks first; resolves to whether the key was removed. */
  onRemove: () => Promise<boolean>;
}

interface KeyFormProps extends Pick<KeyCardProps, 'saving' | 'error' | 'onSave' | 'onEdit'> {
  canStore: boolean;
  /** Replacing a key: the field takes the focus, and Cancel keeps the one in use. */
  onCancel: (() => void) | null;
  onSaved: () => void;
}

/**
 * The key's field. It's uncontrolled and has no `name`, so the key is never
 * in React's state, the mutation cache or a URL (a form sent before the page
 * hydrates), and it's cleared once saved. `new-password` keeps the browser
 * from filling in the momoshtrem password, which would go to Anthropic.
 */
function KeyForm({ canStore, saving, error, onSave, onEdit, onCancel, onSaved }: KeyFormProps) {
  const id = useId();
  const field = useRef<HTMLInputElement>(null);
  const [empty, setEmpty] = useState(false);

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    if (saving) return;
    if (!field.current?.value.trim()) {
      setEmpty(true);
      field.current?.focus();
      return;
    }
    try {
      await onSave(() => field.current?.value ?? '');
    } catch {
      field.current?.focus();
      return;
    }
    if (field.current) field.current.value = '';
    onSaved();
  };

  return (
    <form className="set-key-form" onSubmit={submit} aria-label="Claude API key">
      <Input
        ref={field}
        id={id}
        type="password"
        label={onCancel ? 'New key' : 'Key'}
        placeholder="sk-ant-…"
        autoComplete="new-password"
        autoCapitalize="off"
        autoCorrect="off"
        spellCheck={false}
        data-1p-ignore
        data-lpignore="true"
        disabled={!canStore}
        readOnly={saving}
        autoFocus={onCancel !== null}
        error={(empty ? 'Paste a key first.' : error) ?? undefined}
        onChange={() => {
          setEmpty(false);
          onEdit();
        }}
        help={
          canStore ? (
            <>
              Create one in the{' '}
              <a className="text-accent-text underline underline-offset-2" href={CONSOLE_KEYS_URL} target="_blank" rel="noopener noreferrer">
                Claude Console <ExternalLink size={13} aria-hidden="true" className="inline align-[-1px]" />
                <span className="sr-only"> (opens in a new tab)</span>
              </a>
              , with a workspace as its scope. momoshtrem tests it before saving.
            </>
          ) : (
            NO_STORE_HELP
          )
        }
      />
      <div className="set-key-actions">
        {onCancel && (
          <Button variant="ghost" disabled={saving} onClick={onCancel}>
            Cancel
          </Button>
        )}
        <Button type="submit" loading={saving} disabled={!canStore}>
          Save key
        </Button>
      </div>
      <p className="sr-only" role="status">
        {saving ? 'Testing the key with Anthropic' : ''}
      </p>
    </form>
  );
}

/**
 * The Claude API key every AI feature runs on (#287), write-only: the card
 * says where the key in use comes from and when it was saved, and takes a
 * new one. It saves on its own, apart from the section's Save bar.
 */
export function KeyCard({ status, onRetry, saving, error, onSave, onEdit, removing, onRemove }: KeyCardProps) {
  const [replacing, setReplacing] = useState(false);
  // What had the focus goes with the form or the buttons: the title takes it
  const focusTitle = () => document.getElementById('ai-key-h')?.focus();

  if (!status) {
    return (
      <SettingsCard id="ai-key" title="Claude API key">
        <div className="set-card-note">
          <Banner
            tone="error"
            role="alert"
            title="Couldn’t load the key’s status"
            action={
              <Button size="sm" onClick={onRetry}>
                <RefreshCw size={15} aria-hidden="true" /> Try again
              </Button>
            }
          >
            The settings below still work.
          </Banner>
        </div>
      </SettingsCard>
    );
  }

  const view = keyView(status);
  const saved = status.source === 'saved';
  const close = () => {
    setReplacing(false);
    onEdit();
    focusTitle();
  };
  const remove = async () => {
    if (!(await onRemove())) return;
    setReplacing(false);
    focusTitle();
  };
  const removeButton = (
    <Button variant="danger-quiet" size="sm" loading={removing} onClick={() => void remove()}>
      Remove<span className="sr-only"> the saved key</span>
    </Button>
  );

  return (
    <SettingsCard
      id="ai-key"
      title="Claude API key"
      description="Picks, Ask and episode mapping run on it. A key saved here is encrypted, and never shown again."
      aside={<StatusPill status={view.pill.status} label={view.pill.label} />}
      focusableTitle
    >
      {view.warning && (
        <div className="set-card-note">
          <Banner tone="warning" title={view.warning.title} action={removeButton}>
            {view.warning.body}
          </Banner>
        </div>
      )}
      {view.current && (
        <SettingRow id="ai-key-current" label={view.current.label} help={view.current.help}>
          {!replacing && (
            <div className="set-key-actions">
              {status.can_store && (
                <Button size="sm" onClick={() => setReplacing(true)}>
                  {saved ? 'Replace' : 'Use another key'}
                </Button>
              )}
              {saved && removeButton}
            </div>
          )}
        </SettingRow>
      )}
      {(view.needsKey || (replacing && view.current)) && (
        <KeyForm
          canStore={status.can_store}
          saving={saving}
          error={error}
          onSave={onSave}
          onEdit={onEdit}
          onCancel={view.needsKey ? null : close}
          onSaved={() => {
            setReplacing(false);
            focusTitle();
          }}
        />
      )}
    </SettingsCard>
  );
}
