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

export function apiErrorMessage(error: unknown, fallback: string): string {
    if (!(error instanceof ApiError) || error.status >= 500) {
        return fallback;
    }

    if (error.code === 'invalid_vacancy' ||
        (error.code === 'unprocessable_entity' && error.field === 'vacancy_text')) {
        return fieldMessages.get('vacancy_text')!;
    }

    if (error.code === 'unprocessable_entity' || error.code === 'resume_rejected') {
        return texts.error.noText;
    }

    if (error.code === 'bad_request' && error.field !== undefined) {
        return fieldMessages.get(error.field) ?? texts.error.checkInput;
    }

    const message = messages.get(error.code);

    if (message !== undefined) {
        return message;
    }

    switch (error.status) {
        case 401:
            return texts.error.signInAgain;
        case 403:
            return texts.error.api.forbidden;
        case 413:
            return texts.error.tooMuchData;
        case 415:
            return messages.get('unsupported_media_type')!;
        case 422:
            return texts.error.checkInputAndFile;
        default:
            return fallback;
    }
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
