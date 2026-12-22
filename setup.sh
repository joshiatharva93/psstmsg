#!/bin/bash

# Ensure .env exists
if [ ! -f .env ]; then
  echo "Copying .env.example to .env..."
  cp .env.example .env
fi

# Generate a local token encryption key if .env doesn't have one yet
if ! grep -q "^TOKEN_ENCRYPTION_KEY=." .env; then
  echo "Generating TOKEN_ENCRYPTION_KEY in .env..."
  key=$(openssl rand -base64 32)
  if grep -q "^TOKEN_ENCRYPTION_KEY=" .env; then
    sed -i '' "s|^TOKEN_ENCRYPTION_KEY=.*|TOKEN_ENCRYPTION_KEY=${key}|" .env
  else
    printf '\nTOKEN_ENCRYPTION_KEY=%s\n' "$key" >> .env
  fi
fi

# Local Redis (production uses Upstash; point REDIS_URL at either)
if ! brew list --formula | grep -q "^redis$"; then
  echo "redis is not installed. Installing via Homebrew..."
  brew install redis
fi
echo "Starting redis via Homebrew services..."
brew services start redis

for i in {1..10}; do
  if redis-cli ping &>/dev/null; then
    echo "Redis is up on localhost:6379."
    break
  fi
  sleep 1
done
if ! redis-cli ping &>/dev/null; then
  echo "ERROR: Redis did not start. Check: brew services list"
  exit 1
fi

# Read APP_URL from .env
echo "Generating manifest.yaml..."
APP_URL=$(grep '^export APP_URL=' .env | cut -d= -f2- || grep '^APP_URL=' .env | cut -d= -f2-)
APP_URL=$(echo "$APP_URL" | sed -e 's/^"//' -e 's/"$//' -e "s/^'//" -e "s/'$//")

if [ -z "$APP_URL" ]; then
  echo "WARNING: APP_URL not found in .env. manifest.yaml might be invalid."
else
  echo "Using APP_URL: $APP_URL"
fi

# Replace __APP_URL__ in manifest.yaml.tmpl and generate manifest.yaml
sed "s|__APP_URL__|${APP_URL}|g" manifest.yaml.tmpl > manifest.yaml

echo "------------------------------------------------------------"
echo "Setup complete!"
echo "You can now run: ./start.sh"
echo "------------------------------------------------------------"
