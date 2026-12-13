import { Button, Spinner } from '@vkontakte/vkui';

import { texts } from '../texts';
import type { AsyncState } from '../types/candidate';

type SessionPanelProps = {
    state: AsyncState;
    error: string;
    onRetry: () => void;
};

export default function SessionPanel({ state, error, onRetry }: SessionPanelProps) {
    const failed = state === 'error';

    return (
        <main className="session-page" aria-busy={!failed}>
            <section className="session-card" aria-labelledby="session-title">
                <h1 id="session-title">{texts.session.title}</h1>

                {failed ? (
                    <>
                        <p role="alert">{error}</p>

                        <Button type="button" size="l" stretched onClick={onRetry}>
                            {texts.session.retry}
                        </Button>
                    </>
                ) : (
                    <div role="status" aria-live="polite">
                        <Spinner size="large" aria-hidden="true" />

                        <p>{texts.session.loading}</p>
                    </div>
                )}
            </section>
        </main>
    );
}
