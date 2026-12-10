FROM python:3.12-slim

ENV PIP_NO_CACHE_DIR=1 \
    PYTHONUNBUFFERED=1 \
    HF_HUB_DISABLE_TELEMETRY=1

RUN pip install "huggingface_hub[hf_transfer]>=0.34" awscli

COPY download.sh /usr/local/bin/download.sh
RUN chmod 0755 /usr/local/bin/download.sh

# OpenShift runs with an arbitrary UID in group 0; /data is the mounted PVC
RUN mkdir -p /data && chgrp -R 0 /data && chmod -R g=u /data
ENV HOME=/data HF_HOME=/data/huggingface
USER 1001
WORKDIR /data

ENTRYPOINT ["/usr/local/bin/download.sh"]
