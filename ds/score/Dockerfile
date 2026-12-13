FROM python:3.12-slim

WORKDIR /app
COPY --chown=65532:65532 server.py .

USER 65532:65532
EXPOSE 8090

ENTRYPOINT ["python", "-u", "/app/server.py"]
