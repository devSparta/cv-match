export class ApiError extends Error {
    constructor(
        public readonly code: string,
        message: string,
        public readonly status: number = 400,
        public readonly field?: string,
    ) {
        super(message);

        this.name = 'ApiError';
    }
}

const messages = new Map<string, string>([
    ['network_error', 'Нет связи с сервисом. Проверьте подключение и попробуйте снова.'],
    ['request_timeout', 'Сервис долго не отвечает. Попробуйте ещё раз.'],
    ['analysis_wait_timeout', 'Анализ ещё не завершился. Нажмите «Повторить анализ», чтобы проверить результат.'],
    ['analysis_timeout', 'Анализ не уложился в отведённое время. Попробуйте запустить его снова.'],
    ['analysis_interrupted', 'Анализ был прерван. Запустите его ещё раз.'],
    ['resume_unavailable', 'Резюме стало недоступно. Загрузите файл заново.'],
    ['invalid_credentials', 'Не подошли email или пароль. Проверьте раскладку и попробуйте снова.'],
    ['email_exists', 'Этот email уже зарегистрирован. Войдите или укажите другой.'],
    ['payload_too_large', 'Файл больше 2 МБ. Выберите файл меньшего размера.'],
    ['unsupported_media_type', 'Мы читаем резюме в форматах TXT, PDF и DOCX. Выберите один из них.'],
    ['unauthorized', 'Войдите в аккаунт и повторите действие.'],
    ['session_expired', 'Срок входа истёк. Войдите снова.'],
    ['refresh_expired', 'Срок входа истёк. Войдите снова.'],
    ['refresh_invalid', 'Не удалось подтвердить вход. Войдите снова.'],
    ['forbidden', 'Нет доступа к этой записи. Выберите запись из своей истории.'],
    ['not_found', 'Запись не найдена. Обновите историю и выберите анализ снова.'],
    ['rate_limited', 'Слишком много попыток. Подождите минуту и попробуйте снова.'],
    ['resume_expired', 'Срок хранения резюме истёк. Выберите файл ещё раз.'],
    ['resume_not_ready', 'Резюме ещё обрабатывается. Подождите и повторите действие.'],
]);

const fieldMessages = new Map<string, string>([
    ['email', 'Проверьте email, например name@example.com.'],
    ['password', 'Используйте пароль от 8 символов. Слишком длинный пароль нужно сократить.'],
    ['file', 'Выберите непустое резюме в формате TXT, PDF или DOCX размером до 2 МБ.'],
    ['vacancy_text', 'Введите текст вакансии от 1 до 20 000 символов.'],
]);

export function apiErrorMessage(error: unknown, fallback: string): string {
    if (!(error instanceof ApiError) || error.status >= 500) {
        return fallback;
    }

    if (error.code === 'invalid_vacancy' ||
        (error.code === 'unprocessable_entity' && error.field === 'vacancy_text')) {
        return fieldMessages.get('vacancy_text')!;
    }

    if (error.code === 'unprocessable_entity' || error.code === 'resume_rejected') {
        return 'В файле не удалось прочитать текст. Выберите TXT, DOCX или PDF с текстовым слоем.';
    }

    if (error.code === 'bad_request' && error.field !== undefined) {
        return fieldMessages.get(error.field) ?? 'Проверьте введённые данные и повторите отправку.';
    }

    const message = messages.get(error.code);

    if (message !== undefined) {
        return message;
    }

    switch (error.status) {
        case 401:
            return 'Не удалось подтвердить вход. Войдите снова.';
        case 403:
            return 'Нет доступа к этой записи. Выберите запись из своей истории.';
        case 413:
            return 'Слишком много данных. Сократите текст или выберите файл меньшего размера.';
        case 415:
            return messages.get('unsupported_media_type')!;
        case 422:
            return 'Проверьте введённые данные и выбранный файл. Исправьте их и повторите отправку.';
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
