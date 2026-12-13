import { useCallback, useEffect, useRef, useState } from 'react';
import { Button, Spinner } from '@vkontakte/vkui';

import { apiErrorMessage } from '../api/apiError';
import { texts } from '../texts';
import type { Vacancy, VacancyPage } from '../types/candidate';
import ErrorMessage from './ErrorMessage';

import './RelatedVacancies.css';

type Props = {
    analysisId: string;
    loadPage: (analysisId: string, cursor: string | null, signal: AbortSignal) => Promise<VacancyPage | null>;
};

function RelatedVacancies({ analysisId, loadPage }: Props) {
    const [items, setItems] = useState<Vacancy[]>([]);
    const [cursor, setCursor] = useState<string | null>(null);
    const [state, setState] = useState<'loading' | 'ready' | 'error' | 'unavailable'>('loading');
    const [errorMessage, setErrorMessage] = useState('');
    const request = useRef<AbortController | null>(null);
    const copy = texts.vacancies;

    const load = useCallback(async (nextCursor: string | null) => {
        if (request.current !== null) {
            return;
        }

        const controller = new AbortController();
        request.current = controller;
        setState('loading');

        try {
            const page = await loadPage(analysisId, nextCursor, controller.signal);
            if (controller.signal.aborted) {
                return;
            }

            if (page === null) {
                setState('unavailable');
                return;
            }

            setItems((previous) => {
                const unique = new Map(previous.map((vacancy) => [vacancy.id, vacancy]));
                for (const vacancy of page.items) {
                    if (!unique.has(vacancy.id)) {
                        unique.set(vacancy.id, vacancy);
                    }
                }

                return [...unique.values()];
            });
            setCursor(page.next_cursor);
            setState('ready');
        } catch (error) {
            if (!controller.signal.aborted) {
                setErrorMessage(apiErrorMessage(error, texts.vacancies.error));
                setState('error');
            }
        } finally {
            if (request.current === controller) {
                request.current = null;
            }
        }
    }, [analysisId, loadPage]);

    useEffect(() => {
        void load(null);

        return () => {
            request.current?.abort();
            request.current = null;
        };
    }, [load]);

    if (state === 'unavailable') {
        return null;
    }

    return (
        <section className="workspace-result related-vacancies" aria-labelledby="related-vacancies-title">
            <h2 id="related-vacancies-title">{copy.title}</h2>

            {items.length > 0 && (
                <ul className="related-vacancies__list">
                    {items.map((vacancy) => (
                        <li key={vacancy.id}>
                            <a href={vacancy.url} target="_blank" rel="noopener noreferrer">{vacancy.title}</a>
                            <span>{copy.score(vacancy.score)}</span>
                        </li>
                    ))}
                </ul>
            )}

            {state === 'loading' && (
                <p className="related-vacancies__loading" role="status">
                    <Spinner size="small" aria-hidden="true" />
                    {copy.loading}
                </p>
            )}

            {state === 'error' && (
                <>
                    <ErrorMessage>{errorMessage}</ErrorMessage>
                    <Button type="button" mode="secondary" onClick={() => void load(cursor)}>
                        {copy.retry}
                    </Button>
                </>
            )}

            {state === 'ready' && (
                cursor !== null ? (
                    <Button type="button" mode="secondary" onClick={() => void load(cursor)}>
                        {copy.more}
                    </Button>
                ) : (
                    <p role="status">{items.length === 0 ? copy.empty : copy.end}</p>
                )
            )}
        </section>
    );
}

export default RelatedVacancies;
