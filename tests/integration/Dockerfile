FROM debian:13

RUN apt-get update && \
    apt-get install -y --no-install-recommends openssh-server openssh-client sudo && \
    rm -rf /var/lib/apt/lists/* && \
    rm -f /etc/ssh/ssh_host_*_key*

RUN useradd -m -s /bin/bash gear && \
    echo "gear ALL=(ALL) NOPASSWD:ALL" > /etc/sudoers.d/gear-test && \
    chmod 0440 /etc/sudoers.d/gear-test

COPY entrypoint.sh /entrypoint.sh
RUN chmod +x /entrypoint.sh

EXPOSE 22
ENTRYPOINT ["/entrypoint.sh"]
