import { parseScore } from '../analysis/scorePresentation';
import { API_BASE_URL } from '../config';

import type {
    AnalysisList,
    AnalysisRecord,
    AuthCredentials,
    CandidateApi,
    CandidateUser,
    CreateAnalysisInput,
    CreateAnalysisOptions,
    Vacancy,
    VacancyPage,
} from '../types/candidate';

import { ApiError } from './apiError';

const requestTimeoutMs = 30_000;
const analysisWaitMs = 60_000;
const pollIntervalMs = 2_000;

type ErrorBody = {
    code?: string;
    message?: string;
    field?: string;
    request_id?: string;
};

type Job = {
    job_id: string;
    status: 'queued' | 'running' | 'done' | 'failed';
};

type WireResult = { score?: unknown } | null;

type WireHistory = {
    items: Array<Omit<AnalysisRecord, 'result'> & { result?: WireResult }>;
    next_cursor?: unknown;
};

type JobStatus = Job & {
    created_at: string;
    score_source?: string;
    vacancy_text?: unknown;
    result?: WireResult;
    error?: ErrorBody;
};

type DraftRequest = CreateAnalysisInput & {
    requestId?: string;
    resumeId?: string;
    parsed?: boolean;
    job?: Job;
};

export function createHttpApi(): CandidateApi {
    let refreshRequest: Promise<void> | null = null;
    let sessionVersion = 0;
    let refreshVersion = 0;
    let authChanging = false;
    let draft: DraftRequest | null = null;

    async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
        const timeout = AbortSignal.timeout(requestTimeoutMs);
        const signal = init.signal ? AbortSignal.any([init.signal, timeout]) : timeout;

        try {
            const response = await fetch(API_BASE_URL + path, {
                ...init,
                credentials: 'include',
                cache: 'no-store',
                signal,
            });

            if (!response.ok) {
                let body: ErrorBody | undefined;

                try {
                    const value = await response.json() as { error?: ErrorBody } | null;
                    body = value?.error;
                } catch (error) {
                    if (signal.aborted || !(error instanceof SyntaxError)) {
                        throw error;
                    }
                }

                throw readApiError(body, response.status, response.headers.get('X-Request-ID'));
            }

            if (response.status === 204 || !response.headers.get('Content-Type')?.includes('application/json')) {
                return undefined as T;
            }

            return await response.json() as T;
        } catch (error) {
            if (init.signal?.aborted || error instanceof ApiError) {
                throw error;
            }

            const requestId = new Headers(init.headers).get('X-Request-ID') ?? undefined;

            if (timeout.aborted) {
                throw new ApiError('request_timeout', '', 0, undefined, requestId);
            }

            if (error instanceof TypeError) {
                throw new ApiError('network_error', '', 0, undefined, requestId);
            }

            throw error;
        }
    }

    async function protectedRequest<T>(path: string, init: RequestInit = {}): Promise<T> {
        const version = sessionVersion;
        const refreshed = refreshVersion;

        try {
            return await request<T>(path, init);
        } catch (error) {
            if (!(error instanceof ApiError) || error.status !== 401 ||
                authChanging || version !== sessionVersion || init.signal?.aborted) {
                throw error;
            }

            try {
                if (refreshed === refreshVersion) {
                    refreshRequest ??= request<void>('/auth/refresh', { method: 'POST' })
                        .then(() => { refreshVersion += 1; })
                        .finally(() => { refreshRequest = null; });

                    await refreshRequest;
                }
            } catch (refreshError) {
                if (refreshError instanceof ApiError && refreshError.status === 401 &&
                    error.code === 'unauthorized' && refreshError.code === 'refresh_invalid') {
                    throw error;
                }

                throw refreshError;
            }

            if (authChanging || version !== sessionVersion || init.signal?.aborted) {
                throw error;
            }

            return request<T>(path, init);
        }
    }

    async function changeSession<T>(run: () => Promise<T>): Promise<T> {
        authChanging = true;
        sessionVersion += 1;

        try {
            await refreshRequest?.catch(() => undefined);

            const value = await run();
            draft = null;

            return value;
        } finally {
            authChanging = false;
        }
    }

    async function listAnalyses(cursor?: string): Promise<AnalysisList> {
        const path = cursor ? '/analyses?cursor=' + encodeURIComponent(cursor) : '/analyses';
        const response = await protectedRequest<WireHistory>(path);
        const items = response.items.map((item) => ({
            ...item,
            vacancy_text: readableVacancy(item.vacancy_text),
            result: { score: parseScore(item.result?.score) },
        }));

        return {
            items,
            next_cursor: typeof response.next_cursor === 'string' && response.next_cursor !== ''
                ? response.next_cursor
                : null,
        };
    }

    async function waitForJob(
        job: Job,
        options: CreateAnalysisOptions,
        headers: Record<string, string>,
    ): Promise<AnalysisRecord> {
        const deadline = AbortSignal.timeout(analysisWaitMs);
        const signal = options.signal ? AbortSignal.any([options.signal, deadline]) : deadline;
        const path = '/analyses/' + encodeURIComponent(job.job_id);

        try {
            options.onPhase?.(job.status === 'queued' ? 'queued' : 'analyzing');

            if (job.status === 'queued' || job.status === 'running') {
                await pause(pollIntervalMs, signal);
            }

            while (true) {
                const state = await protectedRequest<JobStatus>(path, { headers, signal });

                if (state.status === 'done') {
                    return analysisRecord(state);
                }

                if (state.status === 'failed') {
                    throw readApiError(state.error, 422, headers['X-Request-ID']);
                }

                options.onPhase?.(state.status === 'queued' ? 'queued' : 'analyzing');
                await pause(pollIntervalMs, signal);
            }
        } catch (error) {
            if (deadline.aborted && !options.signal?.aborted) {
                throw new ApiError('analysis_wait_timeout', '', 0, undefined, headers['X-Request-ID']);
            }

            throw error;
        }
    }

    return {
        register: (input) => request<void>('/auth/register', jsonPost(input)),

        login: (input: AuthCredentials) => changeSession(async () => {
            await request<void>('/auth/login', jsonPost(input));

            return request<CandidateUser>('/me');
        }),

        me: () => protectedRequest<CandidateUser>('/me'),

        logout: () => changeSession(() => request<void>('/auth/logout', { method: 'POST' })),

        listAnalyses,

        async listVacancies(analysisId, cursor, signal) {
            const path = '/analyses/' + encodeURIComponent(analysisId) + '/vacancies';
            const query = cursor === null ? '' : '?cursor=' + encodeURIComponent(cursor);
            const page = await protectedRequest<unknown>(path + query, { signal });

            return page === undefined ? null : readVacancyPage(page);
        },

        async getAnalysis(analysisId) {
            const status = await protectedRequest<JobStatus>('/analyses/' + encodeURIComponent(analysisId));

            return analysisRecord(status);
        },

        async createAnalysis(input, options = {}) {
            const vacancyText = input.vacancyText.trim();
            const attempt = draft?.resumeFile === input.resumeFile && draft.vacancyText === vacancyText
                ? draft
                : { resumeFile: input.resumeFile, vacancyText, requestId: globalThis.crypto?.randomUUID?.() };

            draft = attempt;

            const signal = options.signal;
            const headers: Record<string, string> = {};

            if (attempt.requestId) {
                headers['X-Request-ID'] = attempt.requestId;
            }

            try {
                if (!attempt.resumeId) {
                    options.onPhase?.('uploading');

                    const body = new FormData();
                    body.append('file', input.resumeFile);
                    const upload = await protectedRequest<{ resume_id: string }>('/resumes', {
                        method: 'POST',
                        headers,
                        body,
                        signal,
                    });

                    attempt.resumeId = upload.resume_id;
                }

                if (!attempt.parsed) {
                    options.onPhase?.('parsing');

                    await protectedRequest('/resumes/' + encodeURIComponent(attempt.resumeId) + '/parse', {
                        method: 'POST',
                        headers,
                        signal,
                    });
                    attempt.parsed = true;
                }

                if (!attempt.job) {
                    options.onPhase?.('starting');

                    attempt.job = await protectedRequest<Job>('/analyses', {
                        ...jsonPost({ resume_id: attempt.resumeId, vacancy_text: vacancyText }, headers),
                        signal,
                    });
                }

                const result = await waitForJob(attempt.job, options, headers);
                const record = { ...result, vacancy_text: result.vacancy_text || vacancyText };

                if (draft === attempt) {
                    draft = null;
                }

                return record;
            } catch (error) {
                if (draft === attempt && error instanceof ApiError && error.status >= 400 && error.status < 500) {
                    draft = null;
                }

                if (error instanceof ApiError && (
                    error.field === 'resume_id' ||
                    (!attempt.parsed && (error.status === 413 || error.status === 415 || error.status === 422))
                )) {
                    throw new ApiError(error.code, error.message, error.status, 'file', error.requestId);
                }

                throw error;
            }
        },
    };
}

function analysisRecord(state: JobStatus): AnalysisRecord {
    if (state.status !== 'done' || !state.score_source) {
        throw new ApiError('invalid_analysis_result', '', 502);
    }

    return {
        analysis_id: state.job_id,
        vacancy_text: readableVacancy(state.vacancy_text),
        created_at: state.created_at,
        score_source: state.score_source,
        result: { score: parseScore(state.result?.score) },
    };
}

function readVacancyPage(value: unknown): VacancyPage {
    const page = value as { items?: unknown; next_cursor?: unknown } | null;
    const cursor = page?.next_cursor;
    if (!Array.isArray(page?.items) || page.items.length > 10 ||
        (cursor !== null && (typeof cursor !== 'string' || cursor.trim() === ''))) {
        throw new ApiError('invalid_response', '', 502);
    }

    return { items: page.items.map(readVacancy), next_cursor: cursor };
}

function readVacancy(value: unknown): Vacancy {
    const item = value as Partial<Record<keyof Vacancy, unknown>> | null;
    const score = parseScore(item?.score);
    const url = typeof item?.url === 'string' ? URL.parse(item.url) : null;

    if (score === null || url === null || url.protocol !== 'https:' || url.username || url.password ||
        typeof item?.id !== 'string' || item.id.trim() === '' ||
        typeof item.title !== 'string' || item.title.trim() === '') {
        throw new ApiError('invalid_response', '', 502);
    }

    return { id: item.id, title: item.title, url: url.href, score };
}

function readableVacancy(value: unknown): string {
    return typeof value === 'string' ? value : '';
}

function readApiError(error: ErrorBody | undefined, status: number, fallbackRequestId?: string | null): ApiError {
    const requestId = typeof error?.request_id === 'string' ? error.request_id.trim() : '';

    return new ApiError(
        typeof error?.code === 'string' ? error.code : 'http_error',
        typeof error?.message === 'string' ? error.message : '',
        status,
        typeof error?.field === 'string' ? error.field : undefined,
        requestId || fallbackRequestId || undefined,
    );
}

function jsonPost(body: object, headers?: Record<string, string>): RequestInit {
    return {
        method: 'POST',
        headers: { ...headers, 'Content-Type': 'application/json' },
        body: JSON.stringify(body),
    };
}

function pause(ms: number, signal: AbortSignal): Promise<void> {
    return new Promise((resolve, reject) => {
        signal.throwIfAborted();

        const timer = setTimeout(() => {
            signal.removeEventListener('abort', abort);
            resolve();
        }, ms);

        function abort() {
            clearTimeout(timer);
            reject(signal.reason);
        }

        signal.addEventListener('abort', abort, { once: true });
    });
}
