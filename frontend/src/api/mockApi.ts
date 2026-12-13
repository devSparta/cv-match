import { ApiError } from './apiError';
import {
    maxFileSize,
    validateEmail,
    validatePassword,
    validateResumeFile,
    validateVacancyText,
} from '../validation/forms';

import type {
    AnalysisRecord,
    CandidateApi,
    CandidateUser,
} from '../types/candidate';

export type { CandidateApi } from '../types/candidate';

export type MockApiOptions = {
    sessionTtlMs?: number;
    now?: () => number;
};

type ApiMethod = keyof CandidateApi;

type MockCandidateApi = CandidateApi & {
    failNext(method: ApiMethod, error?: ApiError): void;
};

type MockAccount = {
    user: CandidateUser;
    password: string;
};

type MockSession = {
    user: CandidateUser;
    expiresAt: number;
};

type StoredAnalysis = {
    userId: string;
    record: AnalysisRecord;
};

function copyAnalysis(analysis: AnalysisRecord): AnalysisRecord {
    return {
        ...analysis,
        result: {
            ...analysis.result,
        },
    };
}

export function createMockApi(
    delayMs: number = 700,
    options: MockApiOptions = {},
): MockCandidateApi {
    const sessionTtlMs = options.sessionTtlMs ?? 60 * 60 * 1000;
    const now = options.now ?? Date.now;

    if (!Number.isFinite(sessionTtlMs) || sessionTtlMs <= 0) {
        throw new Error('Mock sessionTtlMs must be a positive finite number');
    }

    const trainingUser = {
        user_id: '1',
        email: 'learner-a@example.invalid',
    };

    let currentSession: MockSession | null = null;
    let nextAnalysisId = 1;
    let nextUserId = 2;

    const analyses: StoredAnalysis[] = [];
    const failures = new Map<ApiMethod, ApiError>();
    const accounts = new Map<string, MockAccount>([
        [trainingUser.email, {
            user: trainingUser,
            password: 'synthetic-password',
        }],
    ]);

    async function simulateRequest(method: ApiMethod): Promise<void> {
        const failure = failures.get(method);

        failures.delete(method);

        await new Promise<void>((resolve) => {
            setTimeout(resolve, delayMs);
        });

        if (failure !== undefined) {
            throw failure;
        }
    }

    async function authorizedRequest(method: ApiMethod): Promise<CandidateUser> {
        const session = currentSession;

        await simulateRequest(method);

        if (session === null) {
            throw new ApiError('unauthorized', 'Mock user is missing', 401);
        }

        if (currentSession !== session) {
            throw new ApiError('session_expired', 'Mock session changed', 401);
        }

        if (now() >= session.expiresAt) {
            throw new ApiError('session_expired', 'Mock session expired', 401);
        }

        return session.user;
    }

    return {
        failNext(method, error = new ApiError('internal_error', 'Controlled mock failure', 500)) {
            failures.set(method, error);
        },

        async register(input) {
            await simulateRequest('register');

            const email = input.email.trim();

            if (validateEmail(email) !== '') {
                throw new ApiError('bad_request', 'Invalid registration email', 400, 'email');
            }

            if (validatePassword(input.password) !== '') {
                throw new ApiError('bad_request', 'Invalid registration password', 400, 'password');
            }

            if (accounts.has(email)) {
                throw new ApiError('email_exists', 'Email already exists', 409, 'email');
            }

            accounts.set(email, {
                user: {
                    user_id: String(nextUserId),
                    email,
                },
                password: input.password,
            });

            nextUserId += 1;
        },

        async login(input) {
            await simulateRequest('login');

            const account = accounts.get(input.email.trim());

            if (account === undefined || input.password !== account.password) {
                throw new ApiError('invalid_credentials', 'Invalid credentials', 401);
            }

            currentSession = {
                user: { ...account.user },
                expiresAt: now() + sessionTtlMs,
            };

            return { ...currentSession.user };
        },

        async me() {
            const user = await authorizedRequest('me');

            return { ...user };
        },

        async logout() {
            const session = currentSession;

            await simulateRequest('logout');

            if (currentSession === session) {
                currentSession = null;
            }
        },

        async createAnalysis(input) {
            const user = await authorizedRequest('createAnalysis');

            const fileError = validateResumeFile(input.resumeFile);

            if (fileError !== '') {
                if (!input.resumeFile) {
                    throw new ApiError('bad_request', 'Resume file is required', 400, 'file');
                }

                if (input.resumeFile.size === 0) {
                    throw new ApiError('unprocessable_entity', 'Empty resume file', 422, 'file');
                }

                if (input.resumeFile.size > maxFileSize) {
                    throw new ApiError('payload_too_large', 'Resume file exceeds limit', 413, 'file');
                }

                throw new ApiError('unsupported_media_type', 'Unsupported resume format', 415, 'file');
            }

            if (validateVacancyText(input.vacancyText) !== '') {
                throw new ApiError('invalid_vacancy', 'Invalid vacancy text', 422, 'vacancy_text');
            }

            const analysis: AnalysisRecord = {
                analysis_id: String(nextAnalysisId),
                vacancy_text: input.vacancyText,
                created_at: new Date().toISOString(),
                score_source: 'mock-v1',
                result: {
                    score: nextAnalysisId % 2 === 1 ? 0 : 100,
                },
            };

            nextAnalysisId += 1;
            analyses.unshift({
                userId: user.user_id,
                record: analysis,
            });

            return copyAnalysis(analysis);
        },

        async listAnalyses(cursor) {
            const user = await authorizedRequest('listAnalyses');
            const records = analyses.filter((item) => item.userId === user.user_id);
            const start = cursor === undefined
                ? 0
                : records.findIndex((item) => item.record.analysis_id === cursor) + 1;

            if (cursor !== undefined && start === 0) {
                throw new ApiError('bad_request', 'Invalid analysis history cursor', 400, 'cursor');
            }

            const page = records.slice(start, start + 10);

            return {
                items: page.map((item) => copyAnalysis(item.record)),
                next_cursor: start + page.length < records.length
                    ? page[page.length - 1].record.analysis_id
                    : null,
            };
        },

        async getAnalysis(analysisId) {
            const user = await authorizedRequest('getAnalysis');

            const analysis = analyses.find((item) => item.record.analysis_id === analysisId);

            if (analysis === undefined) {
                throw new ApiError('not_found', 'Analysis not found', 404);
            }

            if (analysis.userId !== user.user_id) {
                throw new ApiError('forbidden', 'Analysis belongs to another user', 403);
            }

            return copyAnalysis(analysis.record);
        },
    };
}
