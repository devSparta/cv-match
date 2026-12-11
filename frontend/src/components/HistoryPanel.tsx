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
import { resultText } from '../texts/analysisResult';
import ErrorMessage from './ErrorMessage';

import './HistoryPanel.css';

type HistoryPanelProps = {
    store: CandidateStore;
};

const HistoryPanel = observer(function HistoryPanel({ store }: HistoryPanelProps) {
    const isLoggingOut = store.authState === 'loading';
    const isLoading = store.historyState === 'loading';

    useEffect(() => {
        void store.loadHistory();
    }, [store]);

    return (
        <main className="workspace-page" aria-labelledby="workspace-title">
            <header className="workspace-page__heading">
                <div>
                    <h1 id="workspace-title">Рабочее пространство</h1>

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
                            aria-label={isLoggingOut ? 'Выходим из аккаунта…' : 'Выйти из аккаунта'}
                            onClick={() => void store.logout()}
                        >
                            Выйти из аккаунта
                        </Button>
                    </div>
                </div>
            </header>

            <ErrorMessage>{store.authError}</ErrorMessage>

            {isLoggingOut && (
                <p role="status" aria-live="polite">Выходим из аккаунта…</p>
            )}

            <section className="workspace-welcome">
                <div className="workspace-welcome__copy">
                    <p className="workspace-eyebrow">РЕЗЮМЕ И ВАКАНСИЯ</p>

                    <h2>Посмотрите, насколько вы подходите друг другу</h2>

                    <p>
                        Загрузите резюме, вставьте текст вакансии и получите оценку соответствия
                        от 0 до 100 - насколько ваш опыт подходит под требования работодателя.
                    </p>
                </div>

                <Button
                    type="button"
                    size="l"
                    disabled={isLoggingOut}
                    onClick={() => store.setScreen('create')}
                >
                    Новый анализ
                </Button>
            </section>

            <section className="history-section" aria-labelledby="history-title">
                <header className="history-section__header">
                    <h2 id="history-title">История анализов</h2>

                    <Button
                        type="button"
                        size="m"
                        mode="secondary"
                        before={<Icon20RefreshOutline aria-hidden="true" />}
                        disabled={isLoading || isLoggingOut}
                        onClick={() => void store.loadHistory()}
                    >
                        Обновить
                    </Button>
                </header>

                {store.historyState === 'idle' && (
                    <div className="workspace-state">
                        <p>Загрузите историю, чтобы посмотреть сохранённые результаты.</p>

                        <Button
                            type="button"
                            size="l"
                            disabled={isLoggingOut}
                            onClick={() => void store.loadHistory()}
                        >
                            Загрузить историю
                        </Button>
                    </div>
                )}

                {isLoading && (
                    <div className="workspace-state" role="status" aria-live="polite" aria-busy="true">
                        <Spinner size="medium" aria-hidden="true" />

                        <p>Загружаем историю анализов…</p>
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
                                Повторить загрузку
                            </Button>
                        </div>
                    </div>
                )}

                {store.historyState === 'success' && store.items.length === 0 && (
                    <div className="workspace-state">
                        <Icon28DocumentOutline aria-hidden="true" />

                        <h3>Анализов пока нет</h3>

                        <p>Создайте первый анализ - здесь появится его результат.</p>

                        <Button
                            type="button"
                            size="l"
                            disabled={isLoggingOut}
                            onClick={() => store.setScreen('create')}
                        >
                            Создать первый анализ
                        </Button>
                    </div>
                )}

                {store.historyState === 'success' && store.items.length > 0 && (
                    <ul className="history-list">
                        {store.items.map((item) => {
                            const score = presentScore(item.result.score);
                            const scoreLabel = score.kind === 'measured'
                                ? resultText.scaleValue(score.score)
                                : resultText.unavailable.title;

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
                                                <span>/ 100</span>
                                            </span>
                                        ) : (
                                            <span className="history-score">
                                                <span>{scoreLabel}</span>
                                            </span>
                                        )}
                                        aria-label={`Открыть анализ ${item.analysis_id}. ${scoreLabel}`}
                                        onClick={() => void store.selectAnalysis(item.analysis_id)}
                                    >
                                        {vacancyPreview(item.vacancy_text) || resultText.vacancyUnavailable}
                                    </SimpleCell>
                                </li>
                            );
                        })}
                    </ul>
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

    return Number.isNaN(date.getTime()) ? 'Дата неизвестна' : date.toLocaleString('ru-RU');
}
