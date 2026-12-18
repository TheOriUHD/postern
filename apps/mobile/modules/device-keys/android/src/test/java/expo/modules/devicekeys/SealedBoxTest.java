package expo.modules.devicekeys;

import static org.junit.Assert.assertArrayEquals;
import static org.junit.Assert.assertEquals;
import static org.junit.Assert.fail;

import java.math.BigInteger;
import java.nio.charset.StandardCharsets;
import java.security.GeneralSecurityException;
import java.security.KeyFactory;
import java.security.KeyPair;
import java.security.PrivateKey;
import java.security.interfaces.ECPublicKey;
import java.security.spec.ECPrivateKeySpec;
import java.util.Base64;

import org.junit.Test;

/** The vector shared with hub/internal/zakeys (TestSealTo) and packages/core/test/zeroaccess.test.ts. */
public class SealedBoxTest {
  private static final String PUB = "BFFcPW6545a5BNP+yn9U/c0MwemXvzddylFa0KbDtANfRTa+OlDzGPv5pUdZAqIhUCvvDVfgjFOyzApW8X2fk1Q=";
  private static final String BOX =
      "AQRRa2Tn/gp+MDQNsGDn19Di/5BzCwh6eeF8tO+IQCtqM5cgxwisCVXHFAHee0cSPTRHUIxdJ4ZJOm2BxGRqht2tPstVZhmWrme629SlweV5hp7Xgd/5OmmppAhTNvJSEhuYPx7wEqLabOp3P2M1nlC3THeg0A1HCSUWxbyJ";

  private static PrivateKey vectorKey() throws GeneralSecurityException {
    byte[] d = new byte[32];
    for (int i = 0; i < 32; i++) d[i] = (byte) (i + 1);
    return KeyFactory.getInstance("EC").generatePrivate(new ECPrivateKeySpec(new BigInteger(1, d), SealedBox.p256()));
  }

  @Test
  public void opensTheBoxGoSealed() throws Exception {
    byte[] pub = Base64.getDecoder().decode(PUB);
    byte[] box = Base64.getDecoder().decode(BOX);
    SealedBox.Agreement device = SealedBox.agreement(vectorKey(), null);
    byte[] pt = SealedBox.open(device, pub, box, SealedBox.PURPOSE_PAIRING);
    assertEquals("account-key-0123456789abcdefghij", new String(pt, StandardCharsets.UTF_8));
    try {
      SealedBox.open(device, pub, box, SealedBox.PURPOSE_PUSH);
      fail("opened a pairing box as a push box");
    } catch (GeneralSecurityException expected) {
      // wrong purpose
    }
  }

  @Test
  public void roundTripsAndEncodesThePublicKey() throws Exception {
    KeyPair mine = SealedBox.generate();
    byte[] pub = SealedBox.encodePublic((ECPublicKey) mine.getPublic());
    assertEquals(65, pub.length);
    assertArrayEquals(pub, SealedBox.encodePublic(SealedBox.decodePublic(pub)));
    byte[] box = SealedBox.sealTo(pub, "hi".getBytes(StandardCharsets.UTF_8), SealedBox.PURPOSE_PUSH);
    assertEquals(1 + 65 + 12 + 2 + 16, box.length);
    byte[] pt = SealedBox.open(SealedBox.agreement(mine.getPrivate(), null), pub, box, SealedBox.PURPOSE_PUSH);
    assertEquals("hi", new String(pt, StandardCharsets.UTF_8));
    try {
      SealedBox.open(SealedBox.agreement(SealedBox.generate().getPrivate(), null), pub, box, SealedBox.PURPOSE_PUSH);
      fail("opened with another device's key");
    } catch (GeneralSecurityException expected) {
      // another key
    }
  }

  @Test
  public void rejectsPointsOffTheCurve() throws Exception {
    byte[] pub = Base64.getDecoder().decode(PUB);
    pub[64] ^= 1;
    try {
      SealedBox.decodePublic(pub);
      fail("accepted a point off the curve");
    } catch (GeneralSecurityException expected) {
      // not on P-256
    }
  }

  @Test
  public void wrapsLikeZakeys() throws Exception {
    byte[] key = new byte[32];
    byte[] wrapped = SealedBox.seal(key, new byte[] {1, 2, 3}, "dek:u1");
    assertArrayEquals(new byte[] {1, 2, 3}, SealedBox.unwrap(key, wrapped, "dek:u1"));
    try {
      SealedBox.unwrap(key, wrapped, "dek:u2");
      fail("opened with the wrong AAD");
    } catch (GeneralSecurityException expected) {
      // wrong user
    }
  }
}
