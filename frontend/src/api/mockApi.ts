import type {
    AnalysisRecord,
    CandidateApi,
    CandidateUser,
} from '../types/candidate';

export type { CandidateApi } from '../types/candidate';

type ApiMethod = keyof CandidateApi;

type MockCandidateApi = CandidateApi & {
    failNext(method: ApiMethod): void;
};

type MockAccount = {
    user: CandidateUser;
    password: string;
};

type StoredAnalysis = {
    userId: string;
    record: AnalysisRecord;
};

const failureMessages: Record<ApiMethod, string> = {
    register: 'Не удалось создать аккаунт. Попробуйте ещё раз',
    login: 'Не удалось войти. Попробуйте ещё раз',
    me: 'Не удалось проверить вход. Повторите попытку',
    logout: 'Не удалось выйти. Попробуйте ещё раз',
    createAnalysis: 'Не удалось выполнить анализ. Попробуйте ещё раз',
    listAnalyses: 'Не удалось загрузить историю. Попробуйте ещё раз',
    getAnalysis: 'Не удалось загрузить результат. Попробуйте ещё раз',
};

function copyAnalysis(analysis: AnalysisRecord): AnalysisRecord {
    return {
        ...analysis,
        result: {
            ...analysis.result,
        },
    };
}

export function createMockApi(delayMs: number = 700): MockCandidateApi {
    const trainingUser: CandidateUser = {
        user_id: '1',
        email: 'learner-a@example.invalid',
    };

    let currentUser: CandidateUser | null = null;
    let nextAnalysisId = 1;
    let nextUserId = 2;

    const analyses: StoredAnalysis[] = [];
    const failures = new Set<ApiMethod>();
    const accounts = new Map<string, MockAccount>([
        [trainingUser.email, {
            user: trainingUser,
            password: 'synthetic-password',
        }],
    ]);

    async function simulateRequest(method: ApiMethod): Promise<void> {
        const shouldFail = failures.delete(method);

        await new Promise<void>((resolve) => {
            setTimeout(resolve, delayMs);
        });

        if (shouldFail) {
            throw new Error(failureMessages[method]);
        }
    }

    async function authorizedRequest(method: ApiMethod): Promise<CandidateUser> {
        const user = currentUser;

        await simulateRequest(method);

        if (user === null) {
            throw new Error('Сначала войдите в аккаунт');
        }

        if (currentUser !== user) {
            throw new Error('Сеанс изменился. Повторите действие после входа');
        }

        return user;
    }

    return {
        failNext(method) {
            failures.add(method);
        },

        async register(input) {
            await simulateRequest('register');

            const email = input.email.trim();

            if (!/^[^\s@]+@[^\s@]+$/.test(email)) {
                throw new Error('Проверьте email, например name@example.com');
            }

            if (Array.from(input.password).length < 8 || new TextEncoder().encode(input.password).length > 72) {
                throw new Error('Пароль должен содержать не менее 8 символов и занимать не больше 72 байт');
            }

            if (accounts.has(email)) {
                throw new Error('Пользователь с таким email уже существует');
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
                throw new Error('Пароль или email неверны');
            }

            currentUser = { ...account.user };

            return { ...currentUser };
        },

        async me() {
            const user = await authorizedRequest('me');

            return { ...user };
        },

        async logout() {
            const user = currentUser;

            await simulateRequest('logout');

            if (currentUser === user) {
                currentUser = null;
            }
        },

        async createAnalysis(input) {
            const user = await authorizedRequest('createAnalysis');

            if (!input.resumeFile || input.resumeFile.size === 0) {
                throw new Error('Выберите непустой файл резюме');
            }

            if (input.resumeFile.size > 2 * 1024 * 1024) {
                throw new Error('Файл слишком большой. Выберите файл размером до 2 МБ');
            }

            if (input.vacancyText.trim() === '' || Array.from(input.vacancyText.trim()).length > 20000) {
                throw new Error('Введите текст вакансии от 1 до 20000 символов');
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

        async listAnalyses() {
            const user = await authorizedRequest('listAnalyses');

            return {
                items: analyses
                    .filter((item) => item.userId === user.user_id)
                    .map((item) => copyAnalysis(item.record)),
            };
        },

        async getAnalysis(analysisId) {
            const user = await authorizedRequest('getAnalysis');

            const analysis = analyses.find((item) => item.record.analysis_id === analysisId);

            if (analysis === undefined) {
                throw new Error('Анализ не найден. Вернитесь в историю');
            }

            if (analysis.userId !== user.user_id) {
                throw new Error('Нет доступа к чужому анализу');
            }

            return copyAnalysis(analysis.record);
        },
    };
}
