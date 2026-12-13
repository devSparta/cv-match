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
import { texts } from '../texts';
import ErrorMessage from './ErrorMessage';
import { validateEmail, validatePassword, validatePasswordRepeat } from '../validation/forms';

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

    const emailValidationError = validateEmail(email);
    const passwordValidationError = validatePassword(password);

    const emailError = emailValidationError || store.authFieldErrors.email || '';
    const passwordError = passwordValidationError || store.authFieldErrors.password || '';
    const passwordRepeatError = validatePasswordRepeat(password, passwordRepeat);

    const showEmailError = emailTouched && emailError !== '';
    const showPasswordError = passwordTouched && passwordError !== '';
    const showPasswordRepeatError = passwordRepeatTouched && passwordRepeatError !== '';

    const canSubmit = emailValidationError === '' &&
        passwordValidationError === '' &&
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
                        {texts.auth.registerTitle}
                    </h1>

                    <p className="login-card__description">
                        {texts.auth.registerDescription}
                    </p>
                </header>

                <form onSubmit={handleSubmit} noValidate aria-busy={isLoading}>
                    <Group mode="plain" separator="hide">
                        <FormItem
                            top={texts.auth.email}
                            htmlFor="register-email"
                            status={showEmailError ? 'error' : 'default'}
                            bottom={showEmailError ? emailError : undefined}
                            bottomId="register-email-error"
                        >
                            <Input
                                id="register-email"
                                name="email"
                                type="email"
                                placeholder={texts.auth.enterEmail}
                                autoComplete="username"
                                value={email}
                                disabled={isLoading}
                                aria-invalid={showEmailError}
                                aria-describedby={showEmailError ? 'register-email-error' : undefined}
                                onChange={(e) => {
                                    setEmail(e.currentTarget.value);
                                    store.clearAuthFieldError('email');
                                }}
                                onBlur={() => setEmailTouched(true)}
                            />
                        </FormItem>

                        <FormItem
                            top={texts.auth.password}
                            htmlFor="register-password"
                            status={showPasswordError ? 'error' : 'default'}
                            bottom={showPasswordError ? passwordError : texts.auth.passwordHelp}
                            bottomId="register-password-description"
                        >
                            <Input
                                id="register-password"
                                name="password"
                                type="password"
                                placeholder={texts.auth.makePassword}
                                autoComplete="new-password"
                                value={password}
                                disabled={isLoading}
                                aria-invalid={showPasswordError}
                                aria-describedby="register-password-description"
                                onChange={(e) => {
                                    setPassword(e.currentTarget.value);
                                    store.clearAuthFieldError('password');
                                }}
                                onBlur={() => setPasswordTouched(true)}
                            />
                        </FormItem>

                        <FormItem
                            top={texts.auth.passwordRepeat}
                            htmlFor="register-password-repeat"
                            status={showPasswordRepeatError ? 'error' : 'default'}
                            bottom={showPasswordRepeatError ? passwordRepeatError : undefined}
                            bottomId="register-password-repeat-error"
                        >
                            <Input
                                id="register-password-repeat"
                                name="password_repeat"
                                type="password"
                                placeholder={texts.auth.enterPasswordAgain}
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
                                {texts.auth.signingUp}
                            </Div>
                        )}

                        <Div>
                            <Button
                                type="submit"
                                size="l"
                                stretched
                                loading={isLoading}
                                disabled={!canSubmit || isLoading}
                                aria-label={isLoading ? texts.auth.signingUp : texts.action.signUp}
                            >
                                {isLoading ? texts.auth.signingUp : texts.action.signUp}
                            </Button>
                        </Div>

                        <Div className="auth-switch">
                            <span>
                                {texts.auth.hasAccount}
                            </span>

                            <Button
                                type="button"
                                mode="link"
                                size="m"
                                disabled={isLoading}
                                onClick={() => store.setScreen('login')}
                            >
                                {texts.action.signIn}
                            </Button>
                        </Div>
                    </Group>
                </form>
            </section>
        </main>
    );
});

export default RegisterPanel;

