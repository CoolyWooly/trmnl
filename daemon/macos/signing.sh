#!/bin/zsh
# Stable local code signing for TRMNL.app.
#
# Ad-hoc signatures change with every build, so macOS forgets the Bluetooth and
# Calendar permissions each time. Signing with one long-lived self-signed
# certificate keeps the app's designated requirement the same across builds.
#
# The identity lives in its own keychain (not the login keychain) with a random
# password stored next to it, so builds never prompt. Nothing here is trusted
# system-wide; macOS does not need that for permissions to stick.
#
#   source macos/signing.sh   -> sets SIGN_KEYCHAIN and SIGN_IDENTITY (creating them on first use)
#   macos/signing.sh info     -> prints where things are

DIR="$HOME/Library/Application Support/trmnl/signing"
SIGN_KEYCHAIN="$DIR/trmnl-signing.keychain-db"
PW_FILE="$DIR/keychain-password"
CERT_NAME="TRMNL Local Code Signing"

_trmnl_create_identity() {
  local tmp pw
  mkdir -p "$DIR" && chmod 700 "$DIR"
  tmp=$(mktemp -d)
  pw=$(/usr/bin/openssl rand -hex 24)
  (umask 077 && print -r -- "$pw" > "$PW_FILE")

  cat > "$tmp/openssl.cnf" <<EOF
[req]
distinguished_name = dn
x509_extensions = ext
prompt = no
[dn]
CN = $CERT_NAME
[ext]
basicConstraints = critical, CA:false
keyUsage = critical, digitalSignature
extendedKeyUsage = critical, codeSigning
subjectKeyIdentifier = hash
EOF
  /usr/bin/openssl req -x509 -newkey rsa:2048 -nodes -days 3650 -config "$tmp/openssl.cnf" \
    -keyout "$tmp/key.pem" -out "$DIR/certificate.pem" 2>/dev/null
  /usr/bin/openssl pkcs12 -export -inkey "$tmp/key.pem" -in "$DIR/certificate.pem" \
    -name "$CERT_NAME" -out "$tmp/identity.p12" -passout "pass:$pw"

  # create-keychain also adds the keychain to the user's search list; put the list back.
  local -a before
  before=("${(@f)$(security list-keychains -d user | sed -e 's/^ *"//' -e 's/"$//')}")
  security create-keychain -p "$pw" "$SIGN_KEYCHAIN"
  security list-keychains -d user -s "${before[@]}"
  security set-keychain-settings "$SIGN_KEYCHAIN" # no auto-lock
  security unlock-keychain -p "$pw" "$SIGN_KEYCHAIN"
  security import "$tmp/identity.p12" -k "$SIGN_KEYCHAIN" -P "$pw" -T /usr/bin/codesign >/dev/null
  security set-key-partition-list -S apple-tool:,apple:,codesign: -s -k "$pw" "$SIGN_KEYCHAIN" >/dev/null

  rm -f "$tmp/key.pem" "$tmp/identity.p12" "$tmp/openssl.cnf"
  rmdir "$tmp"
  echo "signing: created \"$CERT_NAME\" in $SIGN_KEYCHAIN"
}

if [[ ! -f "$SIGN_KEYCHAIN" || ! -f "$PW_FILE" ]]; then
  _trmnl_create_identity
fi
security unlock-keychain -p "$(<"$PW_FILE")" "$SIGN_KEYCHAIN"
# Sign by certificate hash: unambiguous even if another cert has the same name.
SIGN_IDENTITY=$(/usr/bin/openssl x509 -in "$DIR/certificate.pem" -noout -fingerprint -sha1 | sed 's/.*=//; s/://g')

# trmnl_codesign ARGS... runs codesign with our identity. codesign only finds
# identities in the keychain search list, so the signing keychain is added for
# the duration of the call and the user's list is put back afterwards.
trmnl_codesign() {
  local -a orig
  local rc=0
  orig=("${(@f)$(security list-keychains -d user | sed -e 's/^ *"//' -e 's/"$//')}")
  security list-keychains -d user -s "${orig[@]}" "$SIGN_KEYCHAIN"
  codesign --force --sign "$SIGN_IDENTITY" "$@" || rc=$?
  security list-keychains -d user -s "${orig[@]}"
  return $rc
}

if [[ "${ZSH_EVAL_CONTEXT:-}" != *:file* && "${1:-}" == "info" ]]; then
  echo "keychain:    $SIGN_KEYCHAIN"
  echo "certificate: $DIR/certificate.pem"
  echo "identity:    $SIGN_IDENTITY ($CERT_NAME)"
  /usr/bin/openssl x509 -in "$DIR/certificate.pem" -noout -enddate
fi
