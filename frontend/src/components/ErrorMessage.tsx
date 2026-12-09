import { Div, FormStatus } from '@vkontakte/vkui';

type ErrorMessageProps = {
    children: string;
};

export default function ErrorMessage({ children }: ErrorMessageProps) {
    if (children === '') {
        return null;
    }

    return (
        <Div>
            <FormStatus mode="error" role="alert">
                {children}
            </FormStatus>
        </Div>
    );
}
