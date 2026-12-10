import { makeAutoObservable, runInAction } from 'mobx';

import { ApiError, apiErrorField, apiErrorMessage } from '../api/apiError';
import {
    hasFieldErrors,
    validateCreateInput,
    validateLoginInput,
    validateRegisterInput,
    type AuthField,
    type AuthFieldErrors,
    type CreateField,
    type CreateFieldErrors,
} from '../validation/forms';

import type {
    AnalysisRecord,
    AsyncState,
    CandidateApi,
    CandidateUser,
    CreateAnalysisInput,
    Screen,
} from '../types/candidate';

export class CandidateStore {
    user: CandidateUser | null = null;
    items: AnalysisRecord[] = [];
    selectedId: string | null = null;
    detail: AnalysisRecord | null = null;
    screen: Screen = 'login';

    sessionState: AsyncState = 'idle';
    authState: AsyncState = 'idle';
    historyState: AsyncState = 'idle';
    createState: AsyncState = 'idle';
    detailState: AsyncState = 'idle';

    sessionError = '';
    authError = '';
    historyError = '';
    createError = '';
    detailError = '';
    authNotice = '';

    authFieldErrors: AuthFieldErrors = {};
    createFieldErrors: CreateFieldErrors = {};

    private sessionVersion = 0;
    private historyRequest = 0;
    private detailRequest = 0;

    constructor(private readonly api: CandidateApi) {
        makeAutoObservable<this, 'api' | 'sessionVersion' | 'historyRequest' | 'detailRequest'>(
            this,
            {
                api: false,
                sessionVersion: false,
                historyRequest: false,
                detailRequest: false,
            },
            { autoBind: true },
        );
    }

    get sessionBlocked(): boolean {
        return this.sessionState === 'loading' || this.sessionState === 'error';
    }

    async checkSession(): Promise<boolean> {
        if (this.sessionState === 'loading' || this.authState === 'loading' || this.createState === 'loading') {
            return false;
        }

        const sessionVersion = this.sessionVersion;

        this.sessionState = 'loading';
        this.sessionError = '';

        try {
            const user = await this.api.me();

            if (sessionVersion !== this.sessionVersion) {
                return false;
            }

            runInAction(() => {
                this.clearProtectedData();
                this.user = user;
                this.authState = 'success';
                this.authError = '';
                this.authNotice = '';
                this.screen = 'list';
                this.sessionState = 'success';
            });

            return true;
        } catch (error) {
            if (sessionVersion !== this.sessionVersion) {
                return false;
            }

            runInAction(() => {
                const expired = error instanceof ApiError && error.code === 'session_expired';

                if (this.handleUnauthorized(error, expired)) {
                    return;
                }

                this.sessionState = 'error';
                this.sessionError = 'Не удалось связаться с сервисом. Повторите проверку.';
            });

            return false;
        }
    }

    setScreen(screen: Screen) {
        if (this.sessionBlocked || this.authState === 'loading') {
            return;
        }

        const isAuthScreen = screen === 'login' || screen === 'register';

        if ((this.user === null && !isAuthScreen) || (this.user !== null && isAuthScreen)) {
            return;
        }

        if (this.screen === 'detail' && screen !== 'detail') {
            this.detailRequest += 1;

            if (this.detailState === 'loading') {
                this.detailState = 'idle';
            }
        }

        if (isAuthScreen) {
            this.authState = 'idle';
            this.authError = '';
            this.authNotice = '';
            this.authFieldErrors = {};
        }

        if (screen === 'create' && this.screen !== 'create' && this.createState !== 'loading') {
            this.createState = 'idle';
            this.createError = '';
            this.createFieldErrors = {};
        }

        this.screen = screen;
    }

    clearAuthFieldError(field: AuthField) {
        delete this.authFieldErrors[field];

        this.authError = '';
    }

    clearCreateFieldError(field: CreateField) {
        delete this.createFieldErrors[field];

        this.createError = '';
    }

    async register(email: string, password: string): Promise<boolean> {
        if (this.sessionBlocked || this.authState === 'loading' || this.user !== null) {
            return false;
        }

        this.authError = '';
        this.authNotice = '';
        this.authFieldErrors = validateRegisterInput({ email, password });

        if (hasFieldErrors(this.authFieldErrors)) {
            this.authState = 'error';

            return false;
        }

        this.authState = 'loading';

        try {
            await this.api.register({ email: email.trim(), password });

            runInAction(() => {
                this.authState = 'success';
                this.authNotice = 'Аккаунт создан. Теперь войдите.';
                this.screen = 'login';
            });

            return true;
        } catch (error) {
            runInAction(() => {
                this.authState = 'error';
                this.setAuthError(error, 'Не удалось создать аккаунт. Попробуйте ещё раз.');
            });

            return false;
        }
    }

    async login(email: string, password: string): Promise<boolean> {
        if (this.sessionBlocked || this.authState === 'loading' || this.user !== null) {
            return false;
        }

        this.authError = '';
        this.authNotice = '';
        this.authFieldErrors = validateLoginInput({ email, password });

        if (hasFieldErrors(this.authFieldErrors)) {
            this.authState = 'error';

            return false;
        }

        this.authState = 'loading';

        try {
            const user = await this.api.login({ email: email.trim(), password });

            runInAction(() => {
                this.clearProtectedData();
                this.user = user;
                this.authState = 'success';
                this.screen = 'list';
            });

            return true;
        } catch (error) {
            runInAction(() => {
                this.authState = 'error';
                this.setAuthError(error, 'Не удалось войти. Попробуйте ещё раз через минуту.');
            });

            return false;
        }
    }

    async logout(): Promise<boolean> {
        if (this.sessionBlocked || this.authState === 'loading' || this.user === null) {
            return false;
        }

        const sessionVersion = this.sessionVersion;

        this.authState = 'loading';
        this.authError = '';
        this.authNotice = '';
        this.authFieldErrors = {};

        try {
            await this.api.logout();

            if (sessionVersion !== this.sessionVersion) {
                return false;
            }

            runInAction(() => {
                this.clearProtectedData();
                this.user = null;
                this.authState = 'idle';
                this.screen = 'login';
            });

            return true;
        } catch (error) {
            if (sessionVersion !== this.sessionVersion) {
                return false;
            }

            runInAction(() => {
                if (this.handleUnauthorized(error)) {
                    return;
                }

                this.authState = 'error';
                this.authError = apiErrorMessage(error, 'Не удалось выйти. Попробуйте ещё раз.');
            });

            return false;
        }
    }

    async loadHistory(): Promise<boolean> {
        if (this.sessionBlocked || this.user === null || this.authState === 'loading') {
            return false;
        }

        const sessionVersion = this.sessionVersion;
        const request = ++this.historyRequest;

        this.historyState = 'loading';
        this.historyError = '';

        try {
            const history = await this.api.listAnalyses();

            if (sessionVersion !== this.sessionVersion || request !== this.historyRequest) {
                return false;
            }

            runInAction(() => {
                this.items = history.items;
                this.historyState = 'success';
            });

            return true;
        } catch (error) {
            if (sessionVersion !== this.sessionVersion || request !== this.historyRequest) {
                return false;
            }

            runInAction(() => {
                if (this.handleUnauthorized(error)) {
                    return;
                }

                this.historyState = 'error';
                this.historyError = apiErrorMessage(error, 'Не удалось загрузить историю. Повторите запрос.');
            });

            return false;
        }
    }

    async createAnalysis(input: CreateAnalysisInput): Promise<boolean> {
        if (this.sessionBlocked || this.user === null || this.authState === 'loading' || this.createState === 'loading') {
            return false;
        }

        const sessionVersion = this.sessionVersion;
        const detailRequest = this.detailRequest;
        const screen = this.screen;

        this.createError = '';
        this.createFieldErrors = validateCreateInput(input);

        if (hasFieldErrors(this.createFieldErrors)) {
            this.createState = 'error';

            return false;
        }

        this.createState = 'loading';

        try {
            const record = await this.api.createAnalysis(input);

            if (sessionVersion !== this.sessionVersion) {
                return false;
            }

            runInAction(() => {
                this.createState = 'success';

                if (screen === this.screen && detailRequest === this.detailRequest) {
                    this.detailRequest += 1;
                    this.selectedId = record.analysis_id;
                    this.detail = record;
                    this.detailState = 'success';
                    this.detailError = '';
                    this.screen = 'detail';
                }
            });

            return true;
        } catch (error) {
            if (sessionVersion !== this.sessionVersion) {
                return false;
            }

            runInAction(() => {
                if (this.handleUnauthorized(error)) {
                    return;
                }

                this.createState = 'error';
                this.setCreateError(error, 'Не удалось выполнить анализ. Попробуйте ещё раз.');
            });

            return false;
        }
    }

    async selectAnalysis(analysisId: string): Promise<boolean> {
        if (this.sessionBlocked || this.user === null || this.authState === 'loading') {
            return false;
        }

        const sessionVersion = this.sessionVersion;
        const request = ++this.detailRequest;

        this.selectedId = analysisId;
        this.detail = null;
        this.detailState = 'loading';
        this.detailError = '';
        this.screen = 'detail';

        try {
            const record = await this.api.getAnalysis(analysisId);

            if (sessionVersion !== this.sessionVersion || request !== this.detailRequest) {
                return false;
            }

            runInAction(() => {
                this.detail = record;
                this.detailState = 'success';
            });

            return true;
        } catch (error) {
            if (sessionVersion !== this.sessionVersion || request !== this.detailRequest) {
                return false;
            }

            runInAction(() => {
                if (this.handleUnauthorized(error)) {
                    return;
                }

                this.detailState = 'error';
                this.detailError = apiErrorMessage(error, 'Не удалось загрузить результат. Повторите запрос.');
            });

            return false;
        }
    }

    private handleUnauthorized(error: unknown, showMessage: boolean = true): boolean {
        if (!(error instanceof ApiError) || error.status !== 401) {
            return false;
        }

        this.clearProtectedData();
        this.user = null;
        this.sessionState = 'success';
        this.sessionError = '';
        this.authState = 'idle';
        this.authNotice = '';
        this.authError = showMessage
            ? apiErrorMessage(error, 'Не удалось подтвердить вход. Войдите снова.')
            : '';
        this.screen = 'login';

        return true;
    }

    private setAuthError(error: unknown, fallback: string) {
        const message = apiErrorMessage(error, fallback);
        const field = apiErrorField(error);

        if (field === 'email' || field === 'password') {
            this.authFieldErrors = { [field]: message };
            this.authError = '';

            return;
        }

        this.authError = message;
    }

    private setCreateError(error: unknown, fallback: string) {
        const message = apiErrorMessage(error, fallback);
        const field = apiErrorField(error);

        if (field === 'file' || field === 'vacancy_text') {
            this.createFieldErrors = { [field]: message };
            this.createError = '';

            return;
        }

        this.createError = message;
    }

    private clearProtectedData() {
        this.sessionVersion += 1;
        this.historyRequest += 1;
        this.detailRequest += 1;

        this.items = [];
        this.selectedId = null;
        this.detail = null;

        this.historyState = 'idle';
        this.createState = 'idle';
        this.detailState = 'idle';

        this.historyError = '';
        this.createError = '';
        this.detailError = '';
        this.authFieldErrors = {};
        this.createFieldErrors = {};
    }
}
