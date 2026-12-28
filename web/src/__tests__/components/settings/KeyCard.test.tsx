import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClientProvider } from '@tanstack/react-query';
import { AiSection } from '@/components/settings/AiSection';
import { ConfirmProvider, ToastProvider } from '@/components/ui';
import { makeQueryClient } from '@/lib/query/client';
import { aiUsage } from '@/mocks/fixtures/recommendations';
import { mockAiKey, mockAiSettings, removeMockAiKey, resetMockAiKey, saveMockAiKey } from '@/mocks/fixtures/settings';
import { setMockScenario } from '@/mocks/scenario';

/** Settings › AI & picks' Claude API key (#287), over the mock's state: what it shows, and that the key stays nowhere in the page. */

const KEY = 'sk-ant-marker-7f3a';
const REFUSED = { error: { code: 'validation_error', message: 'Anthropic doesn’t accept that key.', field: 'api_key' } };

const originalFetch = global.fetch;
const answer = (status: number, body?: unknown) => ({ ok: status < 300, status, json: async () => body, clone: () => answer(status, body) }) as Response;

/** The keys PUT was sent. */
let sent: string[];

beforeEach(() => {
  resetMockAiKey();
  sent = [];
  global.fetch = (async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input);
    if (url.endsWith('/api/settings/ai/usage')) return answer(200, aiUsage());
    if (!url.endsWith('/api/settings/ai/key')) return answer(200, mockAiSettings());
    if (init?.method === 'DELETE') return answer(200, removeMockAiKey());
    if (init?.method !== 'PUT') return answer(200, mockAiKey());
    const { api_key } = JSON.parse(String(init.body)) as { api_key: string };
    sent.push(api_key);
    return api_key.startsWith('sk-ant-') ? answer(200, saveMockAiKey()) : answer(422, REFUSED);
  }) as typeof fetch;
});
afterEach(() => {
  global.fetch = originalFetch;
  setMockScenario(null);
});

function renderSection() {
  const client = makeQueryClient();
  render(
    <QueryClientProvider client={client}>
      <ToastProvider>
        <ConfirmProvider>
          <AiSection />
        </ConfirmProvider>
      </ToastProvider>
    </QueryClientProvider>
  );
  return client;
}

const card = () => screen.findByRole('region', { name: 'Claude API key' });
const paste = (field: HTMLElement, value: string) => fireEvent.change(field, { target: { value } });
const save = (scope: HTMLElement) => fireEvent.click(within(scope).getByRole('button', { name: 'Save key' }));

/** Everything TanStack holds: queries, and mutations with their variables, called when they're functions. */
function cached(client: ReturnType<typeof makeQueryClient>): string {
  const mutations = client.getMutationCache().getAll().map(({ state }) => {
    const { variables } = state;
    return { ...state, variables: typeof variables === 'function' ? (variables as () => unknown)() : variables, error: String(state.error) };
  });
  return JSON.stringify([mutations, client.getQueryCache().getAll().map((query) => query.state)]);
}

describe('KeyCard', () => {
  it('saves a key, turns the section on, and keeps the key nowhere', async () => {
    setMockScenario('ai-off');
    const client = renderSection();
    const region = await card();
    expect(within(region).getByText('Not set up')).toBeInTheDocument();
    expect(screen.getByText('No Anthropic key on this server')).toBeInTheDocument();
    const field = within(region).getByLabelText('Key');
    expect(field).toHaveAttribute('type', 'password');
    expect(field).toHaveAttribute('autocomplete', 'new-password');
    // Sent as a plain form, it would go in the URL
    expect(field).not.toHaveAttribute('name');

    save(region);
    expect(field).toHaveAccessibleDescription(/^Paste a key first\./);

    paste(field, KEY);
    save(region);
    expect(await screen.findByText('Key saved')).toBeInTheDocument();
    expect(within(region).getByText('In use')).toBeInTheDocument();
    expect(within(region).queryByLabelText('Key')).not.toBeInTheDocument();
    expect(screen.queryByText('No Anthropic key on this server')).not.toBeInTheDocument();
    expect(screen.getByRole('switch', { name: 'Write personal picks' })).toBeEnabled();
    expect(within(region).getByRole('heading', { name: 'Claude API key' })).toHaveFocus();

    expect(sent).toEqual([KEY]);
    expect(cached(client)).not.toContain('marker');
    expect(document.documentElement.outerHTML).not.toContain('marker');
    for (const input of document.querySelectorAll('input')) expect(input.value).not.toContain('marker');
  });

  it('a refused key: why, on the field, which keeps it to fix; editing clears the error', async () => {
    const client = renderSection();
    const region = await card();
    expect(within(region).getByText('Saved here')).toBeInTheDocument();
    fireEvent.click(within(region).getByRole('button', { name: 'Replace' }));
    const field = within(region).getByLabelText('New key');
    expect(field).toHaveFocus();

    paste(field, 'marker-not-a-key');
    save(region);
    await waitFor(() => expect(field).toHaveAccessibleDescription(/^Anthropic doesn’t accept that key\./));
    expect(field).toHaveAttribute('aria-invalid', 'true');
    expect(field).toHaveFocus();
    const failed = client.getMutationCache().getAll().map((mutation) => typeof mutation.state.variables);
    expect(failed).toEqual(['function']);

    paste(field, KEY);
    await waitFor(() => expect(field).not.toHaveAttribute('aria-invalid'));
    fireEvent.click(within(region).getByRole('button', { name: 'Cancel' }));
    expect(within(region).queryByLabelText('New key')).not.toBeInTheDocument();
    expect(within(region).getByRole('button', { name: 'Replace' })).toBeInTheDocument();
    expect(cached(client)).not.toContain('marker');
  });

  it('removes the saved key only once confirmed', async () => {
    renderSection();
    const region = await card();
    const remove = () => fireEvent.click(within(region).getByRole('button', { name: 'Remove the saved key' }));
    remove();
    fireEvent.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Cancel' }));
    await waitFor(() => expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument());
    expect(within(region).getByText('In use')).toBeInTheDocument();

    remove();
    fireEvent.click(within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Remove key' }));
    expect(await screen.findByText('Key removed')).toBeInTheDocument();
    expect(await within(region).findByLabelText('Key')).toBeInTheDocument();
    expect(screen.getByText('No Anthropic key on this server')).toBeInTheDocument();
  });

  it('without SECRET_KEY the field is off and says why', async () => {
    setMockScenario('ai-key-no-secret');
    renderSection();
    const region = await card();
    expect(within(region).getByLabelText('Key')).toBeDisabled();
    expect(within(region).getByLabelText('Key')).toHaveAccessibleDescription(/needs SECRET_KEY in the server’s \.env/);
    expect(within(region).getByRole('button', { name: 'Save key' })).toBeDisabled();
  });

  it('an unreadable key asks for it again', async () => {
    setMockScenario('ai-key-unreadable');
    renderSection();
    const region = await card();
    expect(within(region).getByText('The saved key can’t be read')).toBeInTheDocument();
    // There is one: the section doesn't say otherwise above it
    expect(screen.queryByText('No Anthropic key on this server')).not.toBeInTheDocument();
    expect(within(region).getByRole('button', { name: 'Remove the saved key' })).toBeInTheDocument();
    paste(within(region).getByLabelText('Key'), KEY);
    save(region);
    expect(await within(region).findByText('Saved here')).toBeInTheDocument();
    expect(within(region).queryByText('The saved key can’t be read')).not.toBeInTheDocument();
  });

  it('the env’s key can be replaced here, not removed', async () => {
    setMockScenario('ai-key-env');
    renderSection();
    const region = await card();
    expect(within(region).getByText('From the server’s .env')).toBeInTheDocument();
    expect(within(region).getByRole('button', { name: 'Use another key' })).toBeInTheDocument();
    expect(within(region).queryByRole('button', { name: /Remove/ })).not.toBeInTheDocument();
  });
});
