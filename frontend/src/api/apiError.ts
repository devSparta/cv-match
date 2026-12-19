import { texts } from '../texts';

export class ApiError extends Error {
    constructor(
        public readonly code: string,
        message: string,
        public readonly status: number = 400,
        public readonly field?: string,
        public readonly requestId?: string,
    ) {
        super(message);

        this.name = 'ApiError';
    }
}

const messages = new Map<string, string>(Object.entries(texts.error.api));
const fieldMessages = new Map<string, string>(Object.entries(texts.error.field));
const messagesByStatus = new Map<number, string>([
    [401, texts.error.signInAgain],
    [403, texts.error.api.forbidden],
    [413, texts.error.tooMuchData],
    [415, texts.error.api.unsupported_media_type],
    [422, texts.error.checkInputAndFile],
]);

export function apiErrorMessage(error: unknown, fallback: string): string {
    if (!(error instanceof ApiError) || error.status >= 500) {
        return fallback;
    }

    if (error.code === 'invalid_vacancy' ||
        (error.code === 'unprocessable_entity' && error.field === 'vacancy_text')) {
        return texts.error.field.vacancy_text;
    }

    if (error.code === 'unprocessable_entity' || error.code === 'resume_rejected') {
        return texts.error.noText;
    }

    if (error.code === 'bad_request' && error.field !== undefined) {
        return fieldMessages.get(error.field) ?? texts.error.checkInput;
    }

    return messages.get(error.code) ?? messagesByStatus.get(error.status) ?? fallback;
}

export function apiErrorField(error: unknown): string | undefined {
    if (!(error instanceof ApiError)) {
        return undefined;
    }

    if ([400, 409, 410, 413, 415, 422].includes(error.status)) {
        return error.field;
    }

    return undefined;
}
