import { observer } from 'mobx-react-lite';
import { Button, Progress, Spinner } from '@vkontakte/vkui';

import { presentScore } from '../analysis/scorePresentation';
import type { CandidateStore } from '../state/candidateStore';
import { resultText } from '../texts/analysisResult';
import type { AnalysisRecord } from '../types/candidate';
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
                    <h1 id="analysis-result-title">{resultText.pageTitle}</h1>

                    <p className="workspace-page__description">
                        {resultText.pageDescription}
                    </p>
                </div>

                <Button
                    type="button"
                    size="l"
                    mode="secondary"
                    onClick={() => store.setScreen('list')}
                >
                    {resultText.back}
                </Button>
            </header>

            {store.detailState === 'loading' && (
                <section className="workspace-result workspace-state" role="status" aria-live="polite" aria-busy="true">
                    <Spinner size="medium" aria-hidden="true" />

                    <p>{resultText.loading}</p>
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
                            {resultText.retry}
                        </Button>
                    </div>
                </section>
            )}

            {(store.detailState === 'idle' || (store.detailState === 'success' && detail === null)) && (
                <section className="workspace-result workspace-state">
                    <h2>{resultText.emptyTitle}</h2>

                    <p>{resultText.emptyDescription}</p>

                    <Button type="button" size="l" onClick={() => store.setScreen('list')}>
                        {resultText.history}
                    </Button>
                </section>
            )}

            {store.detailState === 'success' && detail !== null && (
                <div className="analysis-detail-grid">
                    <ResultSummary detail={detail} />

                    <section className="analysis-detail-vacancy" aria-labelledby="result-vacancy-title">
                        <h2 id="result-vacancy-title">{resultText.vacancy}</h2>

                        <p>{detail.vacancy_text.trim() || resultText.vacancyUnavailable}</p>
                    </section>
                </div>
            )}
        </main>
    );
});

export default AnalysisDetailPanel;

function ResultSummary({ detail }: { detail: AnalysisRecord }) {
    const presentation = presentScore(detail.result.score);
    const copy = presentation.kind === 'measured'
        ? resultText.measured.bands[presentation.band]
        : resultText[presentation.kind];

    return (
        <section className="workspace-result analysis-detail-score" aria-labelledby="result-summary-title">
            <h2 id="result-summary-title">{copy.title}</h2>
            {presentation.kind === 'measured' && (
                <p className="analysis-detail-explanation">{resultText.measured.explanation}</p>
            )}

            <div className="analysis-detail-next">
                <h3>{resultText.nextStep}</h3>
                <p>{copy.nextStep}</p>
            </div>

            {presentation.kind !== 'unavailable' && (
                <div className="analysis-detail-measure">
                    <p className="analysis-detail-number" aria-label={resultText.scaleValue(presentation.score)}>
                        <strong>{presentation.score}</strong>
                        <span>{resultText.scale}</span>
                    </p>

                    <Progress value={presentation.score} height={8} aria-hidden="true" />
                </div>
            )}

            <p className="analysis-detail-meta">
                <time dateTime={detail.created_at}>
                    {new Date(detail.created_at).toLocaleString('ru-RU')}
                </time>
            </p>
        </section>
    );
}
