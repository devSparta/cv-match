import { useEffect } from 'react';
import { observer } from 'mobx-react-lite';

import {
    Icon20DoorArrowRightOutline,
    Icon20RefreshOutline,
    Icon28DocumentOutline,
} from '@vkontakte/icons';

import { Button, SimpleCell, Spinner } from '@vkontakte/vkui';

import { presentScore } from '../analysis/scorePresentation';
import type { CandidateStore } from '../state/candidateStore';
import { texts } from '../texts';
import ErrorMessage from './ErrorMessage';

import './HistoryPanel.css';

type HistoryPanelProps = {
    store: CandidateStore;
};

const HistoryPanel = observer(function HistoryPanel({ store }: HistoryPanelProps) {
    const isLoggingOut = store.authState === 'loading';
    const isLoading = store.historyState === 'loading';
    const loadingMore = store.historyMoreState === 'loading';

    useEffect(() => {
        void store.loadHistory();
    }, [store]);

    return (
        <main className="workspace-page" aria-labelledby="workspace-title">
            <header className="workspace-page__heading">
                <div>
                    <h1 id="workspace-title">{texts.history.title}</h1>

                    <div className="workspace-account">
                        <span className="workspace-account__email">{store.user?.email}</span>

                        <Button
                            className="workspace-account__logout"
                            type="button"
                            size="m"
                            mode="link"
                            before={<Icon20DoorArrowRightOutline aria-hidden="true" />}
                            loading={isLoggingOut}
                            disabled={isLoggingOut}
                            aria-label={isLoggingOut ? texts.auth.signingOut : texts.action.signOut}
                            onClick={() => void store.logout()}
                        >
                            {texts.action.signOut}
                        </Button>
                    </div>
                </div>
            </header>

            <ErrorMessage>{store.authError}</ErrorMessage>

            {isLoggingOut && (
                <p role="status" aria-live="polite">{texts.auth.signingOut}</p>
            )}

            <section className="workspace-welcome">
                <div className="workspace-welcome__copy">
                    <h2>{texts.history.welcome}</h2>

                    <p>
                        {texts.history.description}
                    </p>
                </div>

                <Button
                    type="button"
                    size="l"
                    disabled={isLoggingOut}
                    onClick={() => store.setScreen('create')}
                >
                    {texts.action.newAnalysis}
                </Button>
            </section>

            <section className="history-section" aria-labelledby="history-title">
                <header className="history-section__header">
                    <h2 id="history-title">{texts.history.section}</h2>

                    <Button
                        type="button"
                        size="m"
                        mode="secondary"
                        before={<Icon20RefreshOutline aria-hidden="true" />}
                        disabled={isLoading || isLoggingOut}
                        onClick={() => void store.loadHistory()}
                    >
                        {texts.action.refresh}
                    </Button>
                </header>

                {store.historyState === 'idle' && (
                    <div className="workspace-state">
                        <p>{texts.history.loadDescription}</p>

                        <Button
                            type="button"
                            size="l"
                            disabled={isLoggingOut}
                            onClick={() => void store.loadHistory()}
                        >
                            {texts.history.load}
                        </Button>
                    </div>
                )}

                {isLoading && (
                    <div className="workspace-state" role="status" aria-live="polite" aria-busy="true">
                        <Spinner size="medium" aria-hidden="true" />

                        <p>{texts.history.loading}</p>
                    </div>
                )}

                {store.historyState === 'error' && (
                    <div className="history-section__error">
                        <ErrorMessage>{store.historyError}</ErrorMessage>

                        <div className="workspace-state__actions">
                            <Button
                                type="button"
                                size="l"
                                disabled={isLoggingOut}
                                onClick={() => void store.loadHistory()}
                            >
                                {texts.history.retry}
                            </Button>
                        </div>
                    </div>
                )}

                {store.historyState === 'success' && store.items.length === 0 && (
                    <div className="workspace-state">
                        <Icon28DocumentOutline aria-hidden="true" />

                        <h3>{texts.history.emptyTitle}</h3>

                        <p>{texts.history.emptyDescription}</p>

                        <Button
                            type="button"
                            size="l"
                            disabled={isLoggingOut}
                            onClick={() => store.setScreen('create')}
                        >
                            {texts.history.first}
                        </Button>
                    </div>
                )}

                {store.items.length > 0 && (
                    <ul className="history-list">
                        {store.items.map((item) => {
                            const score = presentScore(item.result.score);
                            const scoreLabel = score.kind === 'measured'
                                ? texts.result.scaleValue(score.score)
                                : texts.result.unavailable.title;

                            return (
                                <li key={item.analysis_id}>
                                    <SimpleCell
                                        Component="button"
                                        type="button"
                                        className="history-row"
                                        multiline
                                        expandable="always"
                                        disabled={isLoggingOut}
                                        subtitle={formatDate(item.created_at)}
                                        after={score.kind === 'measured' ? (
                                            <span className="history-score">
                                                {score.score}
                                                <span>{texts.result.scaleShort}</span>
                                            </span>
                                        ) : (
                                            <span className="history-score">
                                                <span>{scoreLabel}</span>
                                            </span>
                                        )}
                                        aria-label={texts.history.open(item.analysis_id, scoreLabel)}
                                        onClick={() => void store.selectAnalysis(item.analysis_id)}
                                    >
                                        {vacancyPreview(item.vacancy_text) || texts.result.vacancyUnavailable}
                                    </SimpleCell>
                                </li>
                            );
                        })}
                    </ul>
                )}

                {store.historyState === 'success' && store.items.length > 0 && (
                    <footer className="history-pagination">
                        <ErrorMessage>{store.historyMoreError}</ErrorMessage>

                        {loadingMore && <p role="status">{texts.history.loadingMore}</p>}

                        {store.historyCursor !== null ? (
                            <Button
                                type="button"
                                mode="secondary"
                                size="l"
                                loading={loadingMore}
                                disabled={loadingMore || isLoggingOut}
                                onClick={() => void store.loadMoreHistory()}
                            >
                                {store.historyMoreState === 'error' ? texts.history.retry : texts.history.more}
                            </Button>
                        ) : (
                            <p role="status">{texts.history.end}</p>
                        )}
                    </footer>
                )}
            </section>
        </main>
    );
});

export default HistoryPanel;

function vacancyPreview(value: string): string {
    const characters = Array.from(value.trim().replace(/\s+/g, ' '));

    return characters.length > 120 ? characters.slice(0, 120).join('') + '…' : characters.join('');
}

function formatDate(value: string): string {
    const date = new Date(value);

    return Number.isNaN(date.getTime()) ? texts.history.unknownDate : date.toLocaleString('ru-RU');
}
