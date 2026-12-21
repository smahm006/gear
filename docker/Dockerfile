FROM debian:13

RUN apt-get update && \
    apt-get install -y --no-install-recommends openssh-server openssh-client && \
    rm -rf /var/lib/apt/lists/* && \
    mkdir -p /run/sshd

RUN useradd -m -s /bin/bash gear && \
    mkdir -p /home/gear/.ssh && \
    ssh-keygen -t ed25519 -N "" -f /home/gear/.ssh/id_ed25519 -C "gear-test-key" && \
    cp /home/gear/.ssh/id_ed25519.pub /home/gear/.ssh/authorized_keys && \
    chown -R gear:gear /home/gear/.ssh && \
    chmod 700 /home/gear/.ssh && \
    chmod 600 /home/gear/.ssh/authorized_keys /home/gear/.ssh/id_ed25519 && \
    chmod 644 /home/gear/.ssh/id_ed25519.pub

EXPOSE 22

CMD ["/usr/sbin/sshd", "-D", "-e", "-h", "/etc/ssh/ssh_host_ed25519_key"]
