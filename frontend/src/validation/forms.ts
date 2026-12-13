import { texts } from '../texts';
import type { AuthCredentials, CreateAnalysisInput } from '../types/candidate';

export type AuthField = 'email' | 'password';
export type CreateField = 'file' | 'vacancy_text';

export type AuthFieldErrors = Partial<Record<AuthField, string>>;
export type CreateFieldErrors = Partial<Record<CreateField, string>>;

export const maxFileSize = 2 * 1024 * 1024;
export const maxVacancyLength = 20000;

const resumeExtensions = new Set(['txt', 'pdf', 'docx']);
const fileSizeFormatter = new Intl.NumberFormat('ru-RU', { maximumFractionDigits: 1 });

export function validateEmail(value: string): string {
    const email = value.trim();

    if (email === '') {
        return texts.auth.enterEmail;
    }

    if (!/^[^\s@]+@[^\s@]+$/.test(email)) {
        return texts.validation.emailExample;
    }

    return '';
}

export function validateLoginPassword(value: string): string {
    return value === '' ? texts.auth.enterPassword : '';
}

export function validatePassword(value: string): string {
    if (value === '') {
        return texts.auth.makePassword;
    }

    if (Array.from(value).length < 8) {
        return texts.validation.passwordShort;
    }

    if (new TextEncoder().encode(value).length > 72) {
        return texts.validation.passwordLong;
    }

    return '';
}

export function validatePasswordRepeat(password: string, value: string): string {
    if (value === '') {
        return texts.auth.passwordRepeat;
    }

    return value === password ? '' : texts.validation.passwordMismatch;
}

export function validateResumeFile(file: File | null | undefined): string {
    if (!file) {
        return texts.validation.requiredFile;
    }

    if (file.size === 0) {
        return texts.validation.emptyFile;
    }

    if (file.size > maxFileSize) {
        return texts.validation.largeFile;
    }

    const extension = file.name.split('.').pop()?.toLowerCase();

    if (!file.name.includes('.') || !extension || !resumeExtensions.has(extension)) {
        return texts.validation.fileType;
    }

    return '';
}

export function validateVacancyText(value: string): string {
    const length = Array.from(value.trim()).length;

    if (length === 0) {
        return texts.validation.vacancyRequired;
    }

    if (length > maxVacancyLength) {
        return texts.validation.vacancyLong;
    }

    return '';
}

export function validateLoginInput(input: AuthCredentials): AuthFieldErrors {
    return {
        email: validateEmail(input.email),
        password: validateLoginPassword(input.password),
    };
}

export function validateRegisterInput(input: AuthCredentials): AuthFieldErrors {
    return {
        email: validateEmail(input.email),
        password: validatePassword(input.password),
    };
}

export function validateCreateInput(input: CreateAnalysisInput): CreateFieldErrors {
    return {
        file: validateResumeFile(input.resumeFile),
        vacancy_text: validateVacancyText(input.vacancyText),
    };
}

export function hasFieldErrors(errors: AuthFieldErrors | CreateFieldErrors): boolean {
    return Object.values(errors).some((message) => Boolean(message));
}

export function formatFileSize(size: number): string {
    if (size < 1024) {
        return texts.validation.bytes(size);
    }

    if (size < 1024 * 1024) {
        return texts.validation.kilobytes(fileSizeFormatter.format(size / 1024));
    }

    return texts.validation.megabytes(fileSizeFormatter.format(size / (1024 * 1024)));
}
