export type Screen = 'login' | 'register' | 'list' | 'create' | 'detail';

export type AsyncState = 'idle' | 'loading' | 'success' | 'error';

export type CandidateUser = {
    user_id: string;
    email: string;
};

export type AuthCredentials = {
    email: string;
    password: string;
};

export type AnalysisRecord = {
    analysis_id: string;
    vacancy_text: string;
    created_at: string;
    score_source: string;
    result: {
        score: number | null;
    };
};

export type CreateAnalysisInput = {
    resumeFile: File;
    vacancyText: string;
};

export type CreatePhase = 'uploading' | 'parsing' | 'starting' | 'queued' | 'analyzing';

export type CreateAnalysisOptions = {
    signal?: AbortSignal;
    onPhase?: (phase: CreatePhase) => void;
};

export type AnalysisList = {
    items: AnalysisRecord[];
};

export type CandidateApi = {
    register(input: AuthCredentials): Promise<void>;
    login(input: AuthCredentials): Promise<CandidateUser>;
    me(): Promise<CandidateUser>;
    logout(): Promise<void>;
    createAnalysis(input: CreateAnalysisInput, options?: CreateAnalysisOptions): Promise<AnalysisRecord>;
    listAnalyses(): Promise<AnalysisList>;
    getAnalysis(analysisId: string): Promise<AnalysisRecord>;
};
