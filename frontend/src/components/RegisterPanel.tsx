import { useState, type FormEvent } from 'react';
import { observer } from 'mobx-react-lite';

import {
    Button,
    Div,
    FormItem,
    Group,
    Input,
} from '@vkontakte/vkui';

import type { CandidateStore } from '../state/candidateStore';
import ErrorMessage from './ErrorMessage';

import './LoginPanel.css';

type RegisterPanelProps = {
    store: CandidateStore;
};

const RegisterPanel = observer(function RegisterPanel({ store }: RegisterPanelProps) {
    const [email, setEmail] = useState('');
    const [password, setPassword] = useState('');
    const [passwordRepeat, setPasswordRepeat] = useState('');

    const [emailTouched, setEmailTouched] = useState(false);
    const [passwordTouched, setPasswordTouched] = useState(false);
    const [passwordRepeatTouched, setPasswordRepeatTouched] = useState(false);

    const emailError = validateEmail(email);
    const passwordError = validatePassword(password);
    const passwordRepeatError = validatePasswordRepeat(password, passwordRepeat);

    const showEmailError = emailTouched && emailError !== '';
    const showPasswordError = passwordTouched && passwordError !== '';
    const showPasswordRepeatError = passwordRepeatTouched && passwordRepeatError !== '';

    const canSubmit = emailError === '' &&
        passwordError === '' &&
        passwordRepeatError === '';

    const isLoading = store.authState === 'loading';

    function handleSubmit(event: FormEvent<HTMLFormElement>) {
        event.preventDefault();

        setEmailTouched(true);
        setPasswordTouched(true);
        setPasswordRepeatTouched(true);

        if (!canSubmit || isLoading) {
            return;
        }

        void store.register(email, password);
    }

    return (
        <main className="login-page">
            <section className="login-card" aria-labelledby="register-title">
                <header className="login-card__header">
                    <h1 id="register-title" className="login-card__title">
                        Регистрация
                    </h1>

                    <p className="login-card__description">
                        Создайте аккаунт, чтобы сохранять резюме и запускать анализ.
                    </p>
                </header>

                <form onSubmit={handleSubmit} noValidate aria-busy={isLoading}>
                    <Group mode="plain" separator="hide">
                        <FormItem
                            top="Email"
                            htmlFor="register-email"
                            status={showEmailError ? 'error' : 'default'}
                            bottom={showEmailError ? emailError : undefined}
                            bottomId="register-email-error"
                        >
                            <Input
                                id="register-email"
                                name="email"
                                type="email"
                                placeholder="Введите email"
                                autoComplete="username"
                                value={email}
                                disabled={isLoading}
                                aria-invalid={showEmailError}
                                aria-describedby={showEmailError ? 'register-email-error' : undefined}
                                onChange={(e) => setEmail(e.currentTarget.value)}
                                onBlur={() => setEmailTouched(true)}
                            />
                        </FormItem>

                        <FormItem
                            top="Пароль"
                            htmlFor="register-password"
                            status={showPasswordError ? 'error' : 'default'}
                            bottom={showPasswordError ? passwordError : 'Не менее 8 символов'}
                            bottomId="register-password-description"
                        >
                            <Input
                                id="register-password"
                                name="password"
                                type="password"
                                placeholder="Придумайте пароль"
                                autoComplete="new-password"
                                value={password}
                                disabled={isLoading}
                                aria-invalid={showPasswordError}
                                aria-describedby="register-password-description"
                                onChange={(e) => setPassword(e.currentTarget.value)}
                                onBlur={() => setPasswordTouched(true)}
                            />
                        </FormItem>

                        <FormItem
                            top="Повторите пароль"
                            htmlFor="register-password-repeat"
                            status={showPasswordRepeatError ? 'error' : 'default'}
                            bottom={showPasswordRepeatError ? passwordRepeatError : undefined}
                            bottomId="register-password-repeat-error"
                        >
                            <Input
                                id="register-password-repeat"
                                name="password_repeat"
                                type="password"
                                placeholder="Введите пароль ещё раз"
                                autoComplete="new-password"
                                value={passwordRepeat}
                                disabled={isLoading}
                                aria-invalid={showPasswordRepeatError}
                                aria-describedby={showPasswordRepeatError ? 'register-password-repeat-error' : undefined}
                                onChange={(e) => setPasswordRepeat(e.currentTarget.value)}
                                onBlur={() => setPasswordRepeatTouched(true)}
                            />
                        </FormItem>

                        <ErrorMessage>{store.authError}</ErrorMessage>

                        {isLoading && (
                            <Div role="status" aria-live="polite">
                                Создаём аккаунт…
                            </Div>
                        )}

                        <Div>
                            <Button
                                type="submit"
                                size="l"
                                stretched
                                loading={isLoading}
                                disabled={!canSubmit || isLoading}
                                aria-label={isLoading ? 'Создаём аккаунт…' : 'Зарегистрироваться'}
                            >
                                {isLoading ? 'Создаём аккаунт…' : 'Зарегистрироваться'}
                            </Button>
                        </Div>

                        <Div className="auth-switch">
                            <span>
                                Уже есть аккаунт?
                            </span>

                            <Button
                                type="button"
                                mode="link"
                                size="m"
                                disabled={isLoading}
                                onClick={() => store.setScreen('login')}
                            >
                                Войти
                            </Button>
                        </Div>
                    </Group>
                </form>
            </section>
        </main>
    );
});

export default RegisterPanel;

function validateEmail(value: string): string {
    const normalizedEmail = value.trim();

    if (normalizedEmail === '') {
        return 'Введите email';
    }

    if (!/^[^\s@]+@[^\s@]+$/.test(normalizedEmail)) {
        return 'Проверьте email, например name@example.com';
    }

    return '';
}

function validatePassword(value: string): string {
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

function validatePasswordRepeat(password: string, value: string): string {
    if (value === '') {
        return 'Повторите пароль';
    }

    if (value !== password) {
        return 'Пароли не совпадают';
    }

    return '';
}
