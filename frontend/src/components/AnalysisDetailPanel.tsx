import { observer } from 'mobx-react-lite';
import { Button, Progress, Spinner } from '@vkontakte/vkui';

import { presentScore } from '../analysis/scorePresentation';
import type { CandidateStore } from '../state/candidateStore';
import { texts } from '../texts';
import type { AnalysisRecord } from '../types/candidate';
import ErrorMessage from './ErrorMessage';
import RelatedVacancies from './RelatedVacancies';

import './AnalysisDetailPanel.css';

type AnalysisDetailPanelProps = {
    store: CandidateStore;
};

const AnalysisDetailPanel = observer(function AnalysisDetailPanel({ store }: AnalysisDetailPanelProps) {
    const detail = store.detail;
    const hasResult = detail !== null && (detail.result.score !== null || detail.vacancy_text.trim() !== '');

    function retry() {
        if (store.selectedId !== null) {
            void store.selectAnalysis(store.selectedId);
        }
    }

    return (
        <main className="workspace-page analysis-detail-page" aria-labelledby="analysis-result-title">
            <header className="workspace-page__heading analysis-detail-heading">
                <h1 id="analysis-result-title">{texts.result.title}</h1>

                <Button
                    type="button"
                    size="m"
                    mode="secondary"
                    onClick={() => store.setScreen('list')}
                >
                    {texts.action.backToHistory}
                </Button>
            </header>

            {store.detailState === 'loading' && (
                <section className="workspace-result workspace-state" role="status" aria-live="polite" aria-busy="true">
                    <Spinner size="medium" aria-hidden="true" />

                    <p>{texts.result.loading}</p>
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
                            {texts.result.retry}
                        </Button>
                    </div>
                </section>
            )}

            {(store.detailState === 'idle' || (store.detailState === 'success' && detail === null)) && (
                <section className="workspace-result workspace-state">
                    <h2>{texts.result.emptyTitle}</h2>

                    <p>{texts.result.emptyDescription}</p>

                    <Button type="button" size="l" onClick={() => store.setScreen('list')}>
                        {texts.result.openHistory}
                    </Button>
                </section>
            )}

            {store.detailState === 'success' && detail !== null && !hasResult && (
                <section className="workspace-result workspace-state">
                    <h2>{texts.result.noDataTitle}</h2>
                    <p>{texts.result.noDataDescription}</p>

                    <Button type="button" size="l" onClick={() => store.setScreen('create')}>
                        {texts.result.backToUpload}
                    </Button>
                </section>
            )}

            {store.detailState === 'success' && detail !== null && hasResult && (
                <>
                    <ResultSummary
                        detail={detail}
                        canRevise={store.canReviseAnalysis}
                        onRevise={store.beginResumeRevision}
                    />

                    {detail.vacancy_text.trim() && (
                        <details className="analysis-detail-vacancy">
                            <summary>{texts.result.vacancy}</summary>
                            <p>{detail.vacancy_text}</p>
                        </details>
                    )}
                    <RelatedVacancies
                        key={detail.analysis_id}
                        analysisId={detail.analysis_id}
                        loadPage={store.listVacancies}
                    />
                </>
            )}
        </main>
    );
});

export default AnalysisDetailPanel;

type ResultSummaryProps = {
    detail: AnalysisRecord;
    canRevise: boolean;
    onRevise: () => void;
};

function ResultSummary({ detail, canRevise, onRevise }: ResultSummaryProps) {
    const presentation = presentScore(detail.result.score);
    const copy = presentation.kind === 'measured'
        ? texts.result.bands[presentation.band]
        : texts.result.unavailable;
    const hasVacancy = detail.vacancy_text.trim() !== '';

    return (
        <section className="workspace-result analysis-detail-summary" aria-labelledby="result-summary-title">
            <div className="analysis-detail-lead">
                <h2 id="result-summary-title">{copy.title}</h2>

                <div className="analysis-detail-next">
                    <h3>{texts.result.nextStep}</h3>
                    <p>{hasVacancy ? copy.nextStep : texts.result.vacancyUnavailableStep}</p>
                </div>

                {hasVacancy && (
                    <Button
                        className="analysis-detail-revise"
                        type="button"
                        size="l"
                        disabled={!canRevise}
                        onClick={onRevise}
                    >
                        {texts.action.reviseResume}
                    </Button>
                )}
            </div>

            {presentation.kind === 'measured' && (
                <div className="analysis-detail-measure">
                    <p className="analysis-detail-number">
                        <strong>{presentation.score}</strong>
                        <span>{texts.result.scale}</span>
                    </p>

                    <Progress value={presentation.score} height={8} aria-hidden="true" />
                    <p className="analysis-detail-explanation">{texts.result.explanation}</p>
                </div>
            )}
        </section>
    );
}
