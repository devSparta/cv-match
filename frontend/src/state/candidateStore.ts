import { makeAutoObservable, runInAction } from 'mobx';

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

    authState: AsyncState = 'idle';
    historyState: AsyncState = 'idle';
    createState: AsyncState = 'idle';
    detailState: AsyncState = 'idle';

    authError = '';
    historyError = '';
    createError = '';
    detailError = '';
    authNotice = '';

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

    setScreen(screen: Screen) {
        if (this.authState === 'loading') {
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
        }

        if (screen === 'create' && this.screen !== 'create' && this.createState !== 'loading') {
            this.createState = 'idle';
            this.createError = '';
        }

        this.screen = screen;
    }

    async register(email: string, password: string): Promise<boolean> {
        if (this.authState === 'loading' || this.user !== null) {
            return false;
        }

        this.authState = 'loading';
        this.authError = '';
        this.authNotice = '';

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
                this.authError = errorMessage(error, 'Не удалось создать аккаунт. Попробуйте ещё раз.');
            });

            return false;
        }
    }

    async login(email: string, password: string): Promise<boolean> {
        if (this.authState === 'loading' || this.user !== null) {
            return false;
        }

        this.authState = 'loading';
        this.authError = '';
        this.authNotice = '';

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
                this.authError = errorMessage(error, 'Не удалось войти. Проверьте данные и повторите.');
            });

            return false;
        }
    }

    async logout(): Promise<boolean> {
        if (this.authState === 'loading' || this.user === null) {
            return false;
        }

        this.authState = 'loading';
        this.authError = '';
        this.authNotice = '';

        try {
            await this.api.logout();

            runInAction(() => {
                this.clearProtectedData();
                this.user = null;
                this.authState = 'idle';
                this.screen = 'login';
            });

            return true;
        } catch (error) {
            runInAction(() => {
                this.authState = 'error';
                this.authError = errorMessage(error, 'Не удалось выйти. Попробуйте ещё раз.');
            });

            return false;
        }
    }

    async loadHistory(): Promise<boolean> {
        if (this.user === null || this.authState === 'loading') {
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
                this.historyState = 'error';
                this.historyError = errorMessage(error, 'Не удалось загрузить историю. Повторите запрос.');
            });

            return false;
        }
    }

    async createAnalysis(input: CreateAnalysisInput): Promise<boolean> {
        if (this.user === null || this.authState === 'loading' || this.createState === 'loading') {
            return false;
        }

        const sessionVersion = this.sessionVersion;
        const detailRequest = this.detailRequest;
        const screen = this.screen;

        this.createState = 'loading';
        this.createError = '';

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
                this.createState = 'error';
                this.createError = errorMessage(error, 'Не удалось выполнить анализ. Попробуйте ещё раз.');
            });

            return false;
        }
    }

    async selectAnalysis(analysisId: string): Promise<boolean> {
        if (this.user === null || this.authState === 'loading') {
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
                this.detailState = 'error';
                this.detailError = errorMessage(error, 'Не удалось загрузить результат. Повторите запрос.');
            });

            return false;
        }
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
    }
}

function errorMessage(error: unknown, fallback: string): string {
    if (error instanceof Error && error.message.trim() !== '') {
        return error.message;
    }

    return fallback;
}
