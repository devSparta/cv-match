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
import type { CreatePhase } from '../types/candidate';

import './CreateAnalysisPanel.css';

type CreateAnalysisPanelProps = {
    store: CandidateStore;
};

const phaseMessages: Record<CreatePhase, string> = {
    uploading: 'Загружаем резюме…',
    parsing: 'Резюме загружено. Извлекаем текст…',
    starting: 'Запускаем анализ…',
    queued: 'Анализ в очереди. Ждём начала…',
    analyzing: 'Сравниваем резюме с вакансией…',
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

    let submitLabel = 'Создать анализ';

    if (isLoading) {
        submitLabel = 'Выполняем анализ…';
    } else if (store.createState === 'error') {
        submitLabel = 'Повторить анализ';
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
            setSelectionError('Перетащите один файл резюме');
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
                    <h1 id="create-analysis-title">Новый анализ</h1>

                    <p className="workspace-page__description">
                        Добавьте резюме и вакансию - сравним опыт и требования.
                    </p>
                </div>
            </header>

            <form className="analysis-form" onSubmit={handleSubmit} noValidate aria-busy={isLoading}>
                <section className="analysis-section" aria-labelledby="resume-section-title">
                    <header className="analysis-section__header">
                        <span className="analysis-step" aria-hidden="true">01</span>

                        <h2 id="resume-section-title">Резюме</h2>
                    </header>

                    <FormItem
                        top="Файл резюме"
                        htmlFor="analysis-resume"
                        status={showFileError ? 'error' : 'default'}
                        bottom={showFileError ? fileError : 'TXT, PDF или DOCX. Размер до 2 МБ.'}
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
                                                ? 'Отпустите файл здесь'
                                                : 'Перетащите резюме сюда'}
                                        </p>

                                        <p className="analysis-drop-zone__hint">
                                            Или выберите файл кнопкой ниже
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
                            {resumeFile === null ? 'Выбрать файл' : 'Выбрать другой файл'}
                        </FileButton>
                    </FormItem>

                    {resumeFile !== null && (
                        <Div role="status" aria-live="polite">
                            <div className="analysis-selected-file">
                                <p className="analysis-file-name">
                                    Файл выбран: {resumeFile.name}
                                </p>

                                <p className="analysis-file-size">
                                    Размер: {formatFileSize(resumeFile.size)}
                                </p>

                                <Button
                                    type="button"
                                    mode="link"
                                    appearance="negative"
                                    disabled={isLoading}
                                    onClick={removeFile}
                                >
                                    Убрать файл
                                </Button>
                            </div>
                        </Div>
                    )}
                </section>

                <section className="analysis-section analysis-section--vacancy" aria-labelledby="vacancy-section-title">
                    <header className="analysis-section__header">
                        <span className="analysis-step" aria-hidden="true">02</span>

                        <h2 id="vacancy-section-title">Вакансия</h2>
                    </header>

                    <FormItem
                        top="Текст вакансии"
                        className="analysis-vacancy-item"
                        htmlFor="analysis-vacancy"
                        status={showVacancyError ? 'error' : 'default'}
                        bottom={showVacancyError
                            ? vacancyError
                            : `От 1 до 20 000 символов. Сейчас: ${vacancyLength}.`}
                        bottomId="analysis-vacancy-description"
                    >
                        <Textarea
                            id="analysis-vacancy"
                            className="analysis-vacancy"
                            name="vacancy"
                            rows={12}
                            grow={false}
                            style={{ maxHeight: 'none' }}
                            placeholder="Вставьте описание вакансии: обязанности, требования и желаемый опыт"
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
                            {phaseMessages[store.createPhase]}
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
                            Назад
                        </Button>

                        <Button
                            type="submit"
                            size="l"
                            loading={isLoading}
                            disabled={!canSubmit || isLoading}
                            aria-label={isLoading ? 'Выполняем анализ…' : undefined}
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

