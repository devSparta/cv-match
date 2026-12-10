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
        return 'Введите email';
    }

    if (!/^[^\s@]+@[^\s@]+$/.test(email)) {
        return 'Проверьте email, например name@example.com';
    }

    return '';
}

export function validateLoginPassword(value: string): string {
    return value === '' ? 'Введите пароль' : '';
}

export function validatePassword(value: string): string {
    if (value === '') {
        return 'Придумайте пароль';
    }

    if (Array.from(value).length < 8) {
        return 'Пароль должен содержать не менее 8 символов';
    }

    if (new TextEncoder().encode(value).length > 72) {
        return 'Пароль слишком длинный. Сократите его';
    }

    return '';
}

export function validatePasswordRepeat(password: string, value: string): string {
    if (value === '') {
        return 'Повторите пароль';
    }

    return value === password ? '' : 'Пароли не совпадают';
}

export function validateResumeFile(file: File | null | undefined): string {
    if (!file) {
        return 'Выберите файл резюме';
    }

    if (file.size === 0) {
        return 'Файл пустой. Выберите резюме с текстом';
    }

    if (file.size > maxFileSize) {
        return 'Файл слишком большой. Выберите резюме размером до 2 МБ';
    }

    const extension = file.name.split('.').pop()?.toLowerCase();

    if (!file.name.includes('.') || !extension || !resumeExtensions.has(extension)) {
        return 'Выберите резюме в формате TXT, PDF или DOCX';
    }

    return '';
}

export function validateVacancyText(value: string): string {
    const length = Array.from(value.trim()).length;

    if (length === 0) {
        return 'Вставьте текст вакансии';
    }

    if (length > maxVacancyLength) {
        return 'Вакансия слишком длинная. Сократите текст до 20 000 символов';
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
        return `${size} Б`;
    }

    if (size < 1024 * 1024) {
        return `${fileSizeFormatter.format(size / 1024)} КБ`;
    }

    return `${fileSizeFormatter.format(size / (1024 * 1024))} МБ`;
}
