import { observer } from 'mobx-react-lite';
import { Button, Spinner } from '@vkontakte/vkui';

import type { CandidateStore } from '../state/candidateStore';
import ErrorMessage from './ErrorMessage';

import './AnalysisDetailPanel.css';

type AnalysisDetailPanelProps = {
    store: CandidateStore;
};

const AnalysisDetailPanel = observer(function AnalysisDetailPanel({ store }: AnalysisDetailPanelProps) {
    const detail = store.detail;

    function retry() {
        if (store.selectedId !== null) {
            void store.selectAnalysis(store.selectedId);
        }
    }

    return (
        <main className="workspace-page" aria-labelledby="analysis-result-title">
            <header className="workspace-page__heading">
                <div>
                    <h1 id="analysis-result-title">Результат анализа</h1>

                    <p className="workspace-page__description">
                        Сравнение резюме с выбранной вакансией
                    </p>
                </div>

                <Button
                    type="button"
                    size="l"
                    mode="secondary"
                    onClick={() => store.setScreen('list')}
                >
                    К истории
                </Button>
            </header>

            {store.detailState === 'loading' && (
                <section className="workspace-result workspace-state" role="status" aria-live="polite" aria-busy="true">
                    <Spinner size="medium" aria-hidden="true" />

                    <p>Загружаем результат анализа…</p>
                </section>
            )}

            {store.detailState === 'error' && (
                <section className="detail-error">
                    <ErrorMessage>{store.detailError}</ErrorMessage>

                    <div className="workspace-state__actions">
                        <Button
                            type="button"
                            size="l"
                            disabled={store.selectedId === null}
                            onClick={retry}
                        >
                            Повторить загрузку результата
                        </Button>
                    </div>
                </section>
            )}

            {(store.detailState === 'idle' || (store.detailState === 'success' && detail === null)) && (
                <section className="workspace-result workspace-state">
                    <h2>Выберите анализ</h2>

                    <p>Откройте запись в истории, чтобы посмотреть результат.</p>

                    <Button type="button" size="l" onClick={() => store.setScreen('list')}>
                        Открыть историю
                    </Button>
                </section>
            )}

            {store.detailState === 'success' && detail !== null && (
                <div className="analysis-detail-grid">
                    <section className="workspace-result analysis-detail-score" aria-label="Оценка соответствия">
                        <p className="workspace-eyebrow">ОЦЕНКА СООТВЕТСТВИЯ</p>

                        <p className="workspace-result__score">
                            <strong>{detail.result.score}</strong>
                            <span>из 100</span>
                        </p>

                        <p className="analysis-detail-meta">
                            <time dateTime={detail.created_at}>
                                {new Date(detail.created_at).toLocaleString('ru-RU')}
                            </time>
                        </p>

                        {detail.score_source === 'mock-v1' && (
                            <p className="analysis-detail-meta">Демонстрационная оценка</p>
                        )}
                    </section>

                    <section className="analysis-detail-vacancy" aria-labelledby="result-vacancy-title">
                        <h2 id="result-vacancy-title">Текст вакансии</h2>

                        <p>{detail.vacancy_text}</p>
                    </section>
                </div>
            )}
        </main>
    );
});

export default AnalysisDetailPanel;
