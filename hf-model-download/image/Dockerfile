FROM python:3.12-slim

ENV PIP_NO_CACHE_DIR=1 \
    PYTHONUNBUFFERED=1 \
    HF_HUB_DISABLE_TELEMETRY=1

# Pick up Debian security fixes newer than the base image
# A new value stops the cached layer being reused, so the latest fixes are installed
ARG APT_REFRESH
RUN apt-get update \
 && apt-get upgrade -y \
 && apt-get install -y --no-install-recommends curl unzip \
 && rm -rf /var/lib/apt/lists/*

# AWS CLI v2 (the pip awscli v1 pins a vulnerable docutils)
RUN ARCH="$(uname -m)" \
 && curl -fsSL "https://awscli.amazonaws.com/awscli-exe-linux-${ARCH}.zip" -o /tmp/awscliv2.zip \
 && unzip -q /tmp/awscliv2.zip -d /tmp \
 && /tmp/aws/install \
 && rm -rf /tmp/aws /tmp/awscliv2.zip \
 && apt-get purge -y --auto-remove curl unzip

RUN pip install "huggingface_hub>=0.34" hf_xet

COPY download.sh /usr/local/bin/download.sh
RUN chmod 0755 /usr/local/bin/download.sh

# OpenShift runs with an arbitrary UID in group 0; /data is the mounted PVC
RUN mkdir -p /data && chgrp -R 0 /data && chmod -R g=u /data
ENV HOME=/data HF_HOME=/data/huggingface
USER 1001
WORKDIR /data

ENTRYPOINT ["/usr/local/bin/download.sh"]
