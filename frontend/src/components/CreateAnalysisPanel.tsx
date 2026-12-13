import { useRef, useState, type ChangeEvent, type DragEvent, type FormEvent } from 'react';
import { observer } from 'mobx-react-lite';
import { Icon28UploadOutline } from '@vkontakte/icons';

import {
    Button,
    Div,
    DropZone,
    File as FileButton,
    FormItem,
    Textarea,
} from '@vkontakte/vkui';

import type { CandidateStore } from '../state/candidateStore';
import ErrorMessage from './ErrorMessage';
import { formatFileSize, validateResumeFile, validateVacancyText } from '../validation/forms';
import { texts } from '../texts';

import './CreateAnalysisPanel.css';

type CreateAnalysisPanelProps = {
    store: CandidateStore;
};

const CreateAnalysisPanel = observer(function CreateAnalysisPanel({ store }: CreateAnalysisPanelProps) {
    const { resumeFile, vacancyText } = store;

    const [fileTouched, setFileTouched] = useState(false);
    const [vacancyTouched, setVacancyTouched] = useState(false);
    const [selectionError, setSelectionError] = useState('');

    const fileInput = useRef<HTMLInputElement>(null);

    const fileValidationError = selectionError || validateResumeFile(resumeFile);
    const vacancyValidationError = validateVacancyText(vacancyText);
    const vacancyLength = Array.from(vacancyText.trim()).length;

    const fileError = fileValidationError || store.createFieldErrors.file || '';
    const vacancyError = vacancyValidationError || store.createFieldErrors.vacancy_text || '';

    const showFileError = (fileTouched || Boolean(store.createFieldErrors.file)) && fileError !== '';
    const showVacancyError = (vacancyTouched || Boolean(store.createFieldErrors.vacancy_text)) && vacancyError !== '';

    const isLoading = store.createState === 'loading';
    const canSubmit = fileValidationError === '' && vacancyValidationError === '';

    let submitLabel = texts.create.submit;

    if (isLoading) {
        submitLabel = texts.create.busy;
    } else if (store.createState === 'error') {
        submitLabel = texts.create.retry;
    }

    function selectFile(file: File) {
        store.setResumeFile(file);
        setSelectionError('');
        setFileTouched(true);
    }

    function handleFileChange(event: ChangeEvent<HTMLInputElement>) {
        const selectedFile = event.currentTarget.files?.[0];

        if (selectedFile !== undefined) {
            selectFile(selectedFile);
        }
    }

    function handleDragOver(event: DragEvent<HTMLDivElement>) {
        event.preventDefault();

        if (isLoading || !event.dataTransfer.types.includes('Files')) {
            event.dataTransfer.dropEffect = 'none';
            event.stopPropagation();

            return;
        }

        event.dataTransfer.dropEffect = 'copy';
    }

    function handleDrop(event: DragEvent<HTMLDivElement>) {
        event.preventDefault();
        event.stopPropagation();

        if (isLoading) {
            return;
        }

        const files = event.dataTransfer.files;

        if (files.length !== 1) {
            setSelectionError(texts.validation.oneFile);
            setFileTouched(true);

            return;
        }

        selectFile(files[0]);

        if (fileInput.current !== null) {
            fileInput.current.value = '';
        }
    }

    function preventFileNavigation(event: DragEvent<HTMLElement>) {
        if (event.dataTransfer.types.includes('Files')) {
            event.preventDefault();
        }
    }

    function removeFile() {
        store.setResumeFile(null);
        setSelectionError('');
        setFileTouched(false);

        if (fileInput.current !== null) {
            fileInput.current.value = '';
        }
    }

    function handleSubmit(event: FormEvent<HTMLFormElement>) {
        event.preventDefault();

        setFileTouched(true);
        setVacancyTouched(true);

        if (!canSubmit || isLoading || resumeFile === null) {
            return;
        }

        void store.createAnalysis({ resumeFile, vacancyText });
    }

    return (
        <main
            className="workspace-page"
            aria-labelledby="create-analysis-title"
            onDragOver={preventFileNavigation}
            onDrop={preventFileNavigation}
        >
            <header className="workspace-page__heading">
                <div>
                    <h1 id="create-analysis-title">{texts.action.newAnalysis}</h1>

                    <p className="workspace-page__description">
                        {texts.create.description}
                    </p>
                </div>
            </header>

            <form className="analysis-form" onSubmit={handleSubmit} noValidate aria-busy={isLoading}>
                <section className="analysis-section" aria-labelledby="resume-section-title">
                    <header className="analysis-section__header">
                        <span className="analysis-step" aria-hidden="true">01</span>

                        <h2 id="resume-section-title">{texts.create.resumeTitle}</h2>
                    </header>

                    <FormItem
                        top={texts.create.resumeFile}
                        htmlFor="analysis-resume"
                        status={showFileError ? 'error' : 'default'}
                        bottom={showFileError ? fileError : texts.create.fileFormats}
                        bottomId="analysis-resume-description"
                    >
                        <div className="analysis-drop-area">
                            <DropZone
                                className="analysis-drop-zone"
                                onDragOver={handleDragOver}
                                onDrop={handleDrop}
                                aria-disabled={isLoading}
                            >
                                {({ active }) => (
                                    <div className="analysis-drop-zone__content">
                                        <span className="analysis-drop-zone__icon">
                                            <Icon28UploadOutline aria-hidden="true" />
                                        </span>

                                        <p className="analysis-drop-zone__title">
                                            {active && !isLoading
                                                ? texts.create.release
                                                : texts.create.drop}
                                        </p>

                                        <p className="analysis-drop-zone__hint">
                                            {texts.create.dropHint}
                                        </p>
                                    </div>
                                )}
                            </DropZone>
                        </div>

                        <FileButton
                            id="analysis-resume"
                            name="resume"
                            getRef={fileInput}
                            accept=".txt,.pdf,.docx,text/plain,application/pdf,application/vnd.openxmlformats-officedocument.wordprocessingml.document"
                            size="l"
                            mode="secondary"
                            stretched
                            disabled={isLoading}
                            aria-invalid={showFileError}
                            aria-describedby="analysis-resume-description"
                            onChange={handleFileChange}
                        >
                            {resumeFile === null ? texts.create.pick : texts.create.replace}
                        </FileButton>
                    </FormItem>

                    {resumeFile !== null && (
                        <Div role="status" aria-live="polite">
                            <div className="analysis-selected-file">
                                <p className="analysis-file-name">
                                    {texts.create.selected(resumeFile.name)}
                                </p>

                                <p className="analysis-file-size">
                                    {texts.create.fileSize(formatFileSize(resumeFile.size))}
                                </p>

                                <Button
                                    type="button"
                                    mode="link"
                                    appearance="negative"
                                    disabled={isLoading}
                                    onClick={removeFile}
                                >
                                    {texts.create.remove}
                                </Button>
                            </div>
                        </Div>
                    )}
                </section>

                <section className="analysis-section analysis-section--vacancy" aria-labelledby="vacancy-section-title">
                    <header className="analysis-section__header">
                        <span className="analysis-step" aria-hidden="true">02</span>

                        <h2 id="vacancy-section-title">{texts.create.vacancy}</h2>
                    </header>

                    <FormItem
                        top={texts.create.vacancyText}
                        className="analysis-vacancy-item"
                        htmlFor="analysis-vacancy"
                        status={showVacancyError ? 'error' : 'default'}
                        bottom={showVacancyError
                            ? vacancyError
                            : texts.create.vacancyLength(vacancyLength)}
                        bottomId="analysis-vacancy-description"
                    >
                        <Textarea
                            id="analysis-vacancy"
                            className="analysis-vacancy"
                            name="vacancy"
                            rows={12}
                            grow={false}
                            style={{ maxHeight: 'none' }}
                            placeholder={texts.create.vacancyPlaceholder}
                            value={vacancyText}
                            disabled={isLoading}
                            aria-invalid={showVacancyError}
                            aria-describedby="analysis-vacancy-description"
                            onChange={(event) => {
                                store.setVacancyText(event.currentTarget.value);
                            }}
                            onBlur={() => setVacancyTouched(true)}
                        />
                    </FormItem>
                </section>

                <div className="analysis-form__footer">
                    <ErrorMessage>{store.createError}</ErrorMessage>

                    {isLoading && (
                        <p className="analysis-progress" role="status" aria-live="polite">
                            {texts.create.phases[store.createPhase]}
                        </p>
                    )}

                    <div className="analysis-actions">
                        <Button
                            type="button"
                            size="l"
                            mode="secondary"
                            disabled={isLoading}
                            onClick={() => store.setScreen('list')}
                        >
                            {texts.action.back}
                        </Button>

                        <Button
                            type="submit"
                            size="l"
                            loading={isLoading}
                            disabled={!canSubmit || isLoading}
                            aria-label={isLoading ? texts.create.busy : undefined}
                        >
                            {submitLabel}
                        </Button>
                    </div>
                </div>
            </form>
        </main>
    );
});

export default CreateAnalysisPanel;

