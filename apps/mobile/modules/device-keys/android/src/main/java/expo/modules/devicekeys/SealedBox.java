package expo.modules.devicekeys;

import java.math.BigInteger;
import java.nio.charset.StandardCharsets;
import java.security.AlgorithmParameters;
import java.security.GeneralSecurityException;
import java.security.KeyFactory;
import java.security.KeyPair;
import java.security.KeyPairGenerator;
import java.security.PrivateKey;
import java.security.SecureRandom;
import java.security.interfaces.ECPublicKey;
import java.security.spec.ECGenParameterSpec;
import java.security.spec.ECParameterSpec;
import java.security.spec.ECPoint;
import java.security.spec.ECPublicKeySpec;
import java.util.Arrays;

import javax.crypto.Cipher;
import javax.crypto.KeyAgreement;
import javax.crypto.Mac;
import javax.crypto.spec.GCMParameterSpec;
import javax.crypto.spec.SecretKeySpec;

/**
 * Zero-access crypto shared with the Hub (hub/internal/zakeys) and packages/core (zeroaccess.ts).
 * Plain JCA, no Android classes, so it runs (and is tested) on any JVM.
 *
 * <p>Sealed box: {@code 0x01 | ephemeral P-256 public key (65, uncompressed) | nonce (12) |
 * AES-256-GCM ciphertext and tag}, key = HKDF-SHA256(ECDH shared secret, salt = ephemeral ‖
 * recipient public key, info = purpose), AAD = purpose.
 *
 * <p>Wrap ({@code zakeys.Seal / Open}): {@code 0x01 | nonce (12) | AES-256-GCM ciphertext and tag}.
 */
public final class SealedBox {
  public static final String PURPOSE_PUSH = "postern-push-v1";
  public static final String PURPOSE_PAIRING = "postern-pairing-v1";

  private static final SecureRandom RANDOM = new SecureRandom();
  private static final BigInteger P =
      new BigInteger("ffffffff00000001000000000000000000000000ffffffffffffffffffffffff", 16);
  private static final BigInteger B =
      new BigInteger("5ac635d8aa3a93e7b3ebbd55769886bc651d06b0cc53b0f63bce3c3e27d2604b", 16);

  private SealedBox() {}

  /** Opens with a private key that may live in a provider (Android Keystore) that can't export it. */
  public interface Agreement {
    byte[] agree(ECPublicKey peer) throws GeneralSecurityException;
  }

  public static ECParameterSpec p256() throws GeneralSecurityException {
    AlgorithmParameters params = AlgorithmParameters.getInstance("EC");
    params.init(new ECGenParameterSpec("secp256r1"));
    return params.getParameterSpec(ECParameterSpec.class);
  }

  /** A fresh software P-256 key pair. */
  public static KeyPair generate() throws GeneralSecurityException {
    KeyPairGenerator g = KeyPairGenerator.getInstance("EC");
    g.initialize(new ECGenParameterSpec("secp256r1"), RANDOM);
    return g.generateKeyPair();
  }

  /** 65-byte uncompressed point. */
  public static byte[] encodePublic(ECPublicKey key) {
    byte[] out = new byte[65];
    out[0] = 4;
    put32(key.getW().getAffineX(), out, 1);
    put32(key.getW().getAffineY(), out, 33);
    return out;
  }

  /** Parses a 65-byte uncompressed point and checks that it is on the curve. */
  public static ECPublicKey decodePublic(byte[] raw) throws GeneralSecurityException {
    if (raw == null || raw.length != 65 || raw[0] != 4) throw new GeneralSecurityException("not a P-256 public key");
    BigInteger x = new BigInteger(1, Arrays.copyOfRange(raw, 1, 33));
    BigInteger y = new BigInteger(1, Arrays.copyOfRange(raw, 33, 65));
    if (x.compareTo(P) >= 0 || y.compareTo(P) >= 0) throw new GeneralSecurityException("not a P-256 public key");
    // y² = x³ − 3x + b (mod p)
    BigInteger left = y.multiply(y).mod(P);
    BigInteger right = x.pow(3).subtract(x.multiply(BigInteger.valueOf(3))).add(B).mod(P);
    if (!left.equals(right)) throw new GeneralSecurityException("point not on P-256");
    ECParameterSpec spec = p256();
    return (ECPublicKey) KeyFactory.getInstance("EC").generatePublic(new ECPublicKeySpec(new ECPoint(x, y), spec));
  }

  /** ECDH with a software (or any exportable) private key. */
  public static Agreement agreement(final PrivateKey key, final String provider) {
    return peer -> {
      KeyAgreement ka = provider == null ? KeyAgreement.getInstance("ECDH") : KeyAgreement.getInstance("ECDH", provider);
      ka.init(key);
      ka.doPhase(peer, true);
      return ka.generateSecret();
    };
  }

  /** Encrypts plaintext so only the holder of the recipient's private key can open it. */
  public static byte[] sealTo(byte[] recipientPublic, byte[] plaintext, String purpose) throws GeneralSecurityException {
    ECPublicKey recipient = decodePublic(recipientPublic);
    KeyPair eph = generate();
    byte[] ephPub = encodePublic((ECPublicKey) eph.getPublic());
    byte[] shared = agreement(eph.getPrivate(), null).agree(recipient);
    byte[] key = boxKey(shared, ephPub, recipientPublic, purpose);
    byte[] inner = seal(key, plaintext, purpose); // 0x01 | nonce | ct
    byte[] out = new byte[1 + 65 + inner.length - 1];
    out[0] = 1;
    System.arraycopy(ephPub, 0, out, 1, 65);
    System.arraycopy(inner, 1, out, 66, inner.length - 1);
    return out;
  }

  /** Opens what sealTo (or the Hub's zakeys.SealTo) sealed to this device. */
  public static byte[] open(Agreement device, byte[] devicePublic, byte[] box, String purpose) throws GeneralSecurityException {
    if (box == null || box.length < 1 + 65 + 12 + 16 || box[0] != 1) throw new GeneralSecurityException("not a sealed box");
    byte[] ephPub = Arrays.copyOfRange(box, 1, 66);
    byte[] shared = device.agree(decodePublic(ephPub));
    byte[] inner = new byte[box.length - 65];
    inner[0] = 1;
    System.arraycopy(box, 66, inner, 1, box.length - 66);
    return unwrap(boxKey(shared, ephPub, devicePublic, purpose), inner, purpose);
  }

  /** zakeys.Seal: 0x01 | nonce | AES-256-GCM(plaintext, aad). */
  public static byte[] seal(byte[] key, byte[] plaintext, String aad) throws GeneralSecurityException {
    byte[] nonce = new byte[12];
    RANDOM.nextBytes(nonce);
    Cipher c = Cipher.getInstance("AES/GCM/NoPadding");
    c.init(Cipher.ENCRYPT_MODE, new SecretKeySpec(key, "AES"), new GCMParameterSpec(128, nonce));
    c.updateAAD(aad.getBytes(StandardCharsets.UTF_8));
    byte[] ct = c.doFinal(plaintext);
    byte[] out = new byte[1 + 12 + ct.length];
    out[0] = 1;
    System.arraycopy(nonce, 0, out, 1, 12);
    System.arraycopy(ct, 0, out, 13, ct.length);
    return out;
  }

  /** zakeys.Open. */
  public static byte[] unwrap(byte[] key, byte[] data, String aad) throws GeneralSecurityException {
    if (key == null || key.length != 32) throw new GeneralSecurityException("key must be 32 bytes");
    if (data == null || data.length < 1 + 12 + 16 || data[0] != 1) throw new GeneralSecurityException("not a wrapped key");
    Cipher c = Cipher.getInstance("AES/GCM/NoPadding");
    c.init(Cipher.DECRYPT_MODE, new SecretKeySpec(key, "AES"), new GCMParameterSpec(128, data, 1, 12));
    c.updateAAD(aad.getBytes(StandardCharsets.UTF_8));
    return c.doFinal(data, 13, data.length - 13);
  }

  static byte[] boxKey(byte[] shared, byte[] eph, byte[] recipient, String purpose) throws GeneralSecurityException {
    byte[] salt = new byte[eph.length + recipient.length];
    System.arraycopy(eph, 0, salt, 0, eph.length);
    System.arraycopy(recipient, 0, salt, eph.length, recipient.length);
    return hkdf(shared, salt, purpose.getBytes(StandardCharsets.UTF_8), 32);
  }

  /** RFC 5869 HKDF-SHA256. */
  static byte[] hkdf(byte[] ikm, byte[] salt, byte[] info, int length) throws GeneralSecurityException {
    Mac mac = Mac.getInstance("HmacSHA256");
    mac.init(new SecretKeySpec(salt.length == 0 ? new byte[32] : salt, "HmacSHA256"));
    byte[] prk = mac.doFinal(ikm);
    mac.init(new SecretKeySpec(prk, "HmacSHA256"));
    byte[] out = new byte[length];
    byte[] t = new byte[0];
    int done = 0;
    for (int i = 1; done < length; i++) {
      mac.update(t);
      mac.update(info);
      mac.update((byte) i);
      t = mac.doFinal();
      int n = Math.min(t.length, length - done);
      System.arraycopy(t, 0, out, done, n);
      done += n;
    }
    return out;
  }

  private static void put32(BigInteger v, byte[] out, int off) {
    byte[] b = v.toByteArray(); // big-endian, maybe with a leading 0 or shorter than 32
    int len = Math.min(b.length, 32);
    System.arraycopy(b, b.length - len, out, off + 32 - len, len);
  }
}
